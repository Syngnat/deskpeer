import CoreVideo
import DeskPeerCore
import Dispatch
import Metal
import MetalKit
import QuartzCore
import UIKit
import WebRTC
import simd

protocol DeskPeerZoomableVideoRenderer: AnyObject {
    var renderDelegate: RTCVideoViewDelegate? { get set }
    func setViewportTransform(zoomScale: Double, panX: Double, panY: Double)
    func setRenderingPaused(_ paused: Bool)
    func updatePreferredFramesPerSecond(_ fps: Int)
}

private struct VideoQuadVertex {
    var position: SIMD2<Float>
    var texCoord: SIMD2<Float>
}

private struct YuvColorUniforms {
    var matrix: simd_float3x3
    var offset: SIMD3<Float>
}

private final class DisplayLinkWeakProxy: NSObject {
    weak var owner: ZoomableMetalVideoView?

    init(owner: ZoomableMetalVideoView) {
        self.owner = owner
        super.init()
    }

    @objc func tick(_ link: CADisplayLink) {
        owner?.handleDisplayLinkTick()
    }
}

/// Custom zero-copy Metal `MTKView` video renderer with GPU vertex/UV-crop zoom & pan.
///
/// Keeps `MTKView.frame == container.bounds` at native Retina scale permanently (zero
/// drawable reallocations during pinch-zoom, zero 4096px clamp blur, zero 268MB iPad Pro
/// VRAM spikes). Renders zero-copy `RTCCVPixelBuffer` NV12 frames via `CVMetalTextureCache`
/// (BT.709/BT.601/BT.2020 full/video range) with an `RTCI420Buffer` planar texture upload
/// fallback, and renders new decoded frames immediately on the main thread (1-VSync lower
/// latency) while coalescing 120Hz pinch/pan static-frame redraws via `CADisplayLink`.
final class ZoomableMetalVideoView: MTKView, MTKViewDelegate, RTCVideoRenderer, DeskPeerZoomableVideoRenderer {
    weak var renderDelegate: RTCVideoViewDelegate?

    private let commandQueue: MTLCommandQueue
    private let nv12Pipeline: MTLRenderPipelineState
    private let i420Pipeline: MTLRenderPipelineState
    private let textureCache: CVMetalTextureCache
    private var softwareUploader: SoftwareFrameUploader!

    private let stateLock = NSLock()
    private var latestFrame: RTCVideoFrame?
    private var lastReportedVideoSize: CGSize = .zero
    private var zoomScale: Double = TouchGestureMath.minZoom
    private var panX: Double = 0.0
    private var panY: Double = 0.0
    private var renderingPaused: Bool = false
    private var needsDraw: Bool = false
    private var immediateDrawScheduled: Bool = false
    private var frameSequence: UInt64 = 0
    private var latestPublishedSequence: UInt64 = 0

    private var displayLink: CADisplayLink?
    private var targetFps: Int = 120

    init?(metalFrame frame: CGRect) {
        guard let metalDevice = MTLCreateSystemDefaultDevice(),
              let queue = metalDevice.makeCommandQueue() else {
            return nil
        }
        guard let library = try? metalDevice.makeLibrary(source: Self.metalShaderSource, options: nil),
              let vertexFn = library.makeFunction(name: "deskpeerVideoVertex"),
              let nv12Fn = library.makeFunction(name: "deskpeerNV12Fragment"),
              let i420Fn = library.makeFunction(name: "deskpeerI420Fragment") else {
            return nil
        }

        let nv12Desc = MTLRenderPipelineDescriptor()
        nv12Desc.vertexFunction = vertexFn
        nv12Desc.fragmentFunction = nv12Fn
        nv12Desc.colorAttachments[0].pixelFormat = .bgra8Unorm

        let i420Desc = MTLRenderPipelineDescriptor()
        i420Desc.vertexFunction = vertexFn
        i420Desc.fragmentFunction = i420Fn
        i420Desc.colorAttachments[0].pixelFormat = .bgra8Unorm

        guard let nv12State = try? metalDevice.makeRenderPipelineState(descriptor: nv12Desc),
              let i420State = try? metalDevice.makeRenderPipelineState(descriptor: i420Desc) else {
            return nil
        }

        var cacheOut: CVMetalTextureCache?
        let cacheStatus = CVMetalTextureCacheCreate(kCFAllocatorDefault, nil, metalDevice, nil, &cacheOut)
        guard cacheStatus == kCVReturnSuccess, let cache = cacheOut else {
            return nil
        }

        self.commandQueue = queue
        self.nv12Pipeline = nv12State
        self.i420Pipeline = i420State
        self.textureCache = cache

        super.init(frame: frame, device: metalDevice)
        self.colorPixelFormat = .bgra8Unorm
        self.clearColor = MTLClearColor(red: 0.05, green: 0.04, blue: 0.06, alpha: 1.0)
        self.framebufferOnly = true
        self.isPaused = true
        self.enableSetNeedsDisplay = false
        self.autoResizeDrawable = true
        self.isOpaque = true
        self.isUserInteractionEnabled = false
        self.softwareUploader = SoftwareFrameUploader(device: metalDevice) { [weak self] frame, sequence in
            self?.handlePreparedSoftwareFrame(frame, sequence: sequence)
        }
        self.delegate = self
    }

    @available(*, unavailable)
    required init(coder: NSCoder) {
        fatalError("init(coder:) is unavailable")
    }

    deinit {
        displayLink?.invalidate()
        displayLink = nil
    }

    override func willMove(toWindow newWindow: UIWindow?) {
        super.willMove(toWindow: newWindow)
        if newWindow == nil {
            tearDownDisplayLink()
        }
    }

    override func didMoveToWindow() {
        super.didMoveToWindow()
        if let screen = window?.screen {
            let nativeScale = screen.scale
            if abs(contentScaleFactor - nativeScale) > 0.01 {
                contentScaleFactor = nativeScale
            }
            updatePreferredFramesPerSecond(max(60, screen.maximumFramesPerSecond))
        }
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        if let screen = window?.screen {
            let nativeScale = screen.scale
            if abs(contentScaleFactor - nativeScale) > 0.01 {
                contentScaleFactor = nativeScale
            }
        }
        scheduleDisplayLinkRedrawOnMain()
    }

    func updatePreferredFramesPerSecond(_ fps: Int) {
        let clamped = max(60, fps)
        targetFps = clamped
        preferredFramesPerSecond = clamped
        if let link = displayLink {
            link.preferredFrameRateRange = CAFrameRateRange(
                minimum: 60,
                maximum: Float(clamped),
                preferred: Float(clamped)
            )
        }
    }

    func setViewportTransform(zoomScale: Double, panX: Double, panY: Double) {
        stateLock.lock()
        let changed = self.zoomScale != zoomScale || self.panX != panX || self.panY != panY
        self.zoomScale = zoomScale
        self.panX = panX
        self.panY = panY
        if changed {
            needsDraw = true
        }
        let paused = renderingPaused
        let hasFrame = latestFrame != nil
        stateLock.unlock()

        if changed && !paused && hasFrame {
            if Thread.isMainThread {
                scheduleDisplayLinkRedrawOnMain()
            } else {
                DispatchQueue.main.async { [weak self] in
                    self?.scheduleDisplayLinkRedrawOnMain()
                }
            }
        }
    }

    func setRenderingPaused(_ paused: Bool) {
        softwareUploader?.setPaused(paused)
        stateLock.lock()
        renderingPaused = paused
        if !paused && latestFrame != nil {
            needsDraw = true
        }
        stateLock.unlock()

        let applyOnMain = { [weak self] in
            guard let self else { return }
            if paused {
                self.displayLink?.isPaused = true
                CVMetalTextureCacheFlush(self.textureCache, 0)
            } else {
                self.scheduleDisplayLinkRedrawOnMain()
            }
        }
        if Thread.isMainThread {
            applyOnMain()
        } else {
            DispatchQueue.main.async(execute: applyOnMain)
        }
    }

    // MARK: - RTCVideoRenderer

    func setSize(_ size: CGSize) {
        guard size.width > 0, size.height > 0 else { return }
        notifyVideoSizeIfChanged(size)
    }

    func renderFrame(_ frame: RTCVideoFrame?) {
        guard let frame else { return }
        let displayedSize = Self.displayedFrameSize(for: frame)
        let isZeroCopyNV12 = Self.isZeroCopyNV12Frame(frame)

        var shouldInvalidateSoftware = false
        var shouldDispatchDraw = false
        var softwareSequence: UInt64?

        stateLock.lock()
        frameSequence &+= 1
        let sequence = frameSequence
        if isZeroCopyNV12 {
            if sequence > latestPublishedSequence {
                latestPublishedSequence = sequence
                shouldInvalidateSoftware = true
                latestFrame = frame
                needsDraw = true
                if !renderingPaused && !immediateDrawScheduled {
                    immediateDrawScheduled = true
                    shouldDispatchDraw = true
                }
            }
        } else if !renderingPaused {
            softwareSequence = sequence
        }
        stateLock.unlock()

        notifyVideoSizeIfChanged(displayedSize)

        if shouldInvalidateSoftware {
            softwareUploader.invalidate(through: sequence)
        }
        if let softwareSequence {
            softwareUploader.submit(frame, sequence: softwareSequence)
        }
        if shouldDispatchDraw {
            DispatchQueue.main.async { [weak self] in
                self?.performImmediateDrawOnMain()
            }
        }
    }

    private func handlePreparedSoftwareFrame(_ frame: RTCVideoFrame, sequence: UInt64) {
        var shouldDispatchDraw = false
        stateLock.lock()
        guard sequence > latestPublishedSequence else {
            stateLock.unlock()
            return
        }
        latestPublishedSequence = sequence
        latestFrame = frame
        needsDraw = true
        if !renderingPaused && !immediateDrawScheduled {
            immediateDrawScheduled = true
            shouldDispatchDraw = true
        }
        stateLock.unlock()
        if shouldDispatchDraw {
            DispatchQueue.main.async { [weak self] in
                self?.performImmediateDrawOnMain()
            }
        }
    }

    private static func isZeroCopyNV12Frame(_ frame: RTCVideoFrame) -> Bool {
        guard let cvBuffer = frame.buffer as? RTCCVPixelBuffer else { return false }
        let pixelFormat = CVPixelBufferGetPixelFormatType(cvBuffer.pixelBuffer)
        return pixelFormat == kCVPixelFormatType_420YpCbCr8BiPlanarFullRange ||
            pixelFormat == kCVPixelFormatType_420YpCbCr8BiPlanarVideoRange
    }

    private func notifyVideoSizeIfChanged(_ size: CGSize) {
        guard size.width > 0, size.height > 0 else { return }
        stateLock.lock()
        let changed = lastReportedVideoSize != size
        if changed {
            lastReportedVideoSize = size
        }
        stateLock.unlock()
        guard changed else { return }
        if Thread.isMainThread {
            renderDelegate?.videoView(self, didChangeVideoSize: size)
        } else {
            DispatchQueue.main.async { [weak self] in
                guard let self else { return }
                self.renderDelegate?.videoView(self, didChangeVideoSize: size)
            }
        }
    }

    private func performImmediateDrawOnMain() {
        stateLock.lock()
        immediateDrawScheduled = false
        let paused = renderingPaused
        let shouldDraw = needsDraw && latestFrame != nil
        stateLock.unlock()

        guard !paused, shouldDraw, window != nil, bounds.width > 0, bounds.height > 0 else { return }
        draw()
    }

    private func ensureDisplayLinkOnMain() -> CADisplayLink {
        if let existing = displayLink {
            return existing
        }
        let proxy = DisplayLinkWeakProxy(owner: self)
        let link = CADisplayLink(target: proxy, selector: #selector(DisplayLinkWeakProxy.tick(_:)))
        link.preferredFrameRateRange = CAFrameRateRange(
            minimum: 60,
            maximum: Float(targetFps),
            preferred: Float(targetFps)
        )
        link.isPaused = true
        link.add(to: .main, forMode: .common)
        displayLink = link
        return link
    }

    private func tearDownDisplayLink() {
        displayLink?.invalidate()
        displayLink = nil
    }

    private func scheduleDisplayLinkRedrawOnMain() {
        guard window != nil, bounds.width > 0, bounds.height > 0 else { return }
        stateLock.lock()
        let paused = renderingPaused
        let hasFrame = latestFrame != nil
        if hasFrame {
            needsDraw = true
        }
        stateLock.unlock()
        guard !paused, hasFrame else { return }
        let link = ensureDisplayLinkOnMain()
        if link.isPaused {
            link.isPaused = false
        }
    }

    fileprivate func handleDisplayLinkTick() {
        stateLock.lock()
        let paused = renderingPaused
        let shouldDraw = needsDraw && latestFrame != nil
        stateLock.unlock()

        if paused || !shouldDraw || window == nil || bounds.width <= 0 || bounds.height <= 0 {
            displayLink?.isPaused = true
            return
        }
        draw()
    }

    // MARK: - MTKViewDelegate

    func mtkView(_ view: MTKView, drawableSizeWillChange size: CGSize) {
        scheduleDisplayLinkRedrawOnMain()
    }

    func draw(in view: MTKView) {
        let frame: RTCVideoFrame?
        let zoom: Double
        let px: Double
        let py: Double
        let paused: Bool

        stateLock.lock()
        paused = renderingPaused
        frame = latestFrame
        zoom = zoomScale
        px = panX
        py = panY
        needsDraw = false
        stateLock.unlock()

        guard !paused,
              window != nil,
              bounds.width > 0,
              bounds.height > 0,
              let frame,
              let renderPass = currentRenderPassDescriptor,
              let drawable = currentDrawable,
              let commandBuffer = commandQueue.makeCommandBuffer(),
              let encoder = commandBuffer.makeRenderCommandEncoder(descriptor: renderPass) else {
            return
        }

        let displayedSize = Self.displayedFrameSize(for: frame)
        let frameW = Int(displayedSize.width)
        let frameH = Int(displayedSize.height)
        guard let crop = TouchGestureMath.computeMetalViewportCrop(
            viewWidth: Double(bounds.width),
            viewHeight: Double(bounds.height),
            frameWidth: frameW,
            frameHeight: frameH,
            zoomScale: zoom,
            panX: px,
            panY: py
        ) else {
            encoder.endEncoding()
            commandBuffer.present(drawable)
            commandBuffer.commit()
            return
        }

        let isZeroCopyNV12 = Self.isZeroCopyNV12Frame(frame)
        var retainedCVTextures: [CVMetalTexture] = []
        var softwareSlotIndex: Int?
        var drew = false

        if isZeroCopyNV12, let cvBuffer = frame.buffer as? RTCCVPixelBuffer {
            let encoded = encodeNV12Frame(
                frame: frame,
                cvBuffer: cvBuffer,
                crop: crop,
                encoder: encoder
            )
            retainedCVTextures = encoded.textures
            drew = encoded.drew
        } else {
            let encoded = encodeSoftwareFrame(
                frame: frame,
                crop: crop,
                encoder: encoder
            )
            softwareSlotIndex = encoded.slot
            drew = encoded.drew
        }

        if !drew && !isZeroCopyNV12 {
            encoder.endEncoding()
            return
        }

        encoder.endEncoding()
        commandBuffer.present(drawable)
        if let softwareSlotIndex, let uploader = softwareUploader {
            commandBuffer.addCompletedHandler { _ in
                uploader.releaseDraw(slot: softwareSlotIndex)
            }
        }
        if !retainedCVTextures.isEmpty {
            let holdTextures = retainedCVTextures
            let holdFrame = frame
            commandBuffer.addCompletedHandler { _ in
                _ = holdTextures
                _ = holdFrame
            }
        }
        commandBuffer.commit()
    }

    private func encodeNV12Frame(
        frame: RTCVideoFrame,
        cvBuffer: RTCCVPixelBuffer,
        crop: TouchGestureMath.MetalViewportCrop,
        encoder: MTLRenderCommandEncoder
    ) -> (textures: [CVMetalTexture], drew: Bool) {
        let pb = cvBuffer.pixelBuffer
        let pixelFormat = CVPixelBufferGetPixelFormatType(pb)
        let yWidth = CVPixelBufferGetWidthOfPlane(pb, 0)
        let yHeight = CVPixelBufferGetHeightOfPlane(pb, 0)
        let uvWidth = CVPixelBufferGetWidthOfPlane(pb, 1)
        let uvHeight = CVPixelBufferGetHeightOfPlane(pb, 1)

        var yCVTex: CVMetalTexture?
        var uvCVTex: CVMetalTexture?
        let yStatus = CVMetalTextureCacheCreateTextureFromImage(
            kCFAllocatorDefault,
            textureCache,
            pb,
            nil,
            .r8Unorm,
            yWidth,
            yHeight,
            0,
            &yCVTex
        )
        let uvStatus = CVMetalTextureCacheCreateTextureFromImage(
            kCFAllocatorDefault,
            textureCache,
            pb,
            nil,
            .rg8Unorm,
            uvWidth,
            uvHeight,
            1,
            &uvCVTex
        )
        guard yStatus == kCVReturnSuccess,
              uvStatus == kCVReturnSuccess,
              let yCVTex,
              let uvCVTex,
              let yMetalTex = CVMetalTextureGetTexture(yCVTex),
              let uvMetalTex = CVMetalTextureGetTexture(uvCVTex) else {
            return ([], false)
        }

        let cropRect = Self.normalizedSourceSubRect(
            cropX: Int(cvBuffer.cropX),
            cropY: Int(cvBuffer.cropY),
            cropWidth: Int(cvBuffer.cropWidth),
            cropHeight: Int(cvBuffer.cropHeight),
            pixelWidth: yWidth,
            pixelHeight: yHeight
        )
        var vertices = Self.buildQuadVertices(
            crop: crop,
            rotationRaw: frame.rotation.rawValue,
            sourceSubRect: cropRect
        )
        let fullRange = (pixelFormat == kCVPixelFormatType_420YpCbCr8BiPlanarFullRange)
        var colorUniforms = Self.yuvUniforms(for: pb, fullRange: fullRange)

        encoder.setRenderPipelineState(nv12Pipeline)
        encoder.setVertexBytes(&vertices, length: MemoryLayout<VideoQuadVertex>.stride * vertices.count, index: 0)
        encoder.setFragmentTexture(yMetalTex, index: 0)
        encoder.setFragmentTexture(uvMetalTex, index: 1)
        encoder.setFragmentBytes(&colorUniforms, length: MemoryLayout<YuvColorUniforms>.stride, index: 0)
        encoder.drawPrimitives(type: .triangleStrip, vertexStart: 0, vertexCount: 4)
        return ([yCVTex, uvCVTex], true)
    }

    private func encodeSoftwareFrame(
        frame: RTCVideoFrame,
        crop: TouchGestureMath.MetalViewportCrop,
        encoder: MTLRenderCommandEncoder
    ) -> (slot: Int?, drew: Bool) {
        guard let software = softwareUploader.textures(for: frame) else {
            return (nil, false)
        }
        var vertices = Self.buildQuadVertices(
            crop: crop,
            rotationRaw: frame.rotation.rawValue,
            sourceSubRect: CGRect(x: 0, y: 0, width: 1, height: 1)
        )
        var colorUniforms = Self.makeYuvUniforms(matrixKind: .bt709, fullRange: false)

        encoder.setRenderPipelineState(i420Pipeline)
        encoder.setVertexBytes(&vertices, length: MemoryLayout<VideoQuadVertex>.stride * vertices.count, index: 0)
        encoder.setFragmentTexture(software.y, index: 0)
        encoder.setFragmentTexture(software.u, index: 1)
        encoder.setFragmentTexture(software.v, index: 2)
        encoder.setFragmentBytes(&colorUniforms, length: MemoryLayout<YuvColorUniforms>.stride, index: 0)
        encoder.drawPrimitives(type: .triangleStrip, vertexStart: 0, vertexCount: 4)
        return (software.slot, true)
    }

    // MARK: - Helpers

    private static func displayedFrameSize(for frame: RTCVideoFrame) -> CGSize {
        let w = CGFloat(frame.width)
        let h = CGFloat(frame.height)
        let rot = ((frame.rotation.rawValue % 180) + 180) % 180
        return rot == 90 ? CGSize(width: h, height: w) : CGSize(width: w, height: h)
    }

    private static func normalizedSourceSubRect(
        cropX: Int,
        cropY: Int,
        cropWidth: Int,
        cropHeight: Int,
        pixelWidth: Int,
        pixelHeight: Int
    ) -> CGRect {
        guard pixelWidth > 0, pixelHeight > 0, cropWidth > 0, cropHeight > 0 else {
            return CGRect(x: 0, y: 0, width: 1, height: 1)
        }
        if cropX == 0 && cropY == 0 && cropWidth == pixelWidth && cropHeight == pixelHeight {
            return CGRect(x: 0, y: 0, width: 1, height: 1)
        }
        let pw = CGFloat(pixelWidth)
        let ph = CGFloat(pixelHeight)
        return CGRect(
            x: CGFloat(cropX) / pw,
            y: CGFloat(cropY) / ph,
            width: CGFloat(cropWidth) / pw,
            height: CGFloat(cropHeight) / ph
        )
    }

    private static func mapRotatedUV(
        u: Double,
        v: Double,
        rotationRaw: Int,
        subRect: CGRect
    ) -> SIMD2<Float> {
        let rawU: Double
        let rawV: Double
        switch ((rotationRaw % 360) + 360) % 360 {
        case 90:
            rawU = v
            rawV = 1.0 - u
        case 180:
            rawU = 1.0 - u
            rawV = 1.0 - v
        case 270:
            rawU = 1.0 - v
            rawV = u
        default:
            rawU = u
            rawV = v
        }
        let finalU = Double(subRect.origin.x) + rawU * Double(subRect.size.width)
        let finalV = Double(subRect.origin.y) + rawV * Double(subRect.size.height)
        return SIMD2<Float>(Float(finalU), Float(finalV))
    }

    private static func buildQuadVertices(
        crop: TouchGestureMath.MetalViewportCrop,
        rotationRaw: Int,
        sourceSubRect: CGRect
    ) -> [VideoQuadVertex] {
        let left = Float(crop.ndcLeft)
        let right = Float(crop.ndcRight)
        let top = Float(crop.ndcTop)
        let bottom = Float(crop.ndcBottom)

        let uvBL = mapRotatedUV(u: crop.u0, v: crop.v1, rotationRaw: rotationRaw, subRect: sourceSubRect)
        let uvBR = mapRotatedUV(u: crop.u1, v: crop.v1, rotationRaw: rotationRaw, subRect: sourceSubRect)
        let uvTL = mapRotatedUV(u: crop.u0, v: crop.v0, rotationRaw: rotationRaw, subRect: sourceSubRect)
        let uvTR = mapRotatedUV(u: crop.u1, v: crop.v0, rotationRaw: rotationRaw, subRect: sourceSubRect)

        return [
            VideoQuadVertex(position: SIMD2<Float>(left, bottom), texCoord: uvBL),
            VideoQuadVertex(position: SIMD2<Float>(right, bottom), texCoord: uvBR),
            VideoQuadVertex(position: SIMD2<Float>(left, top), texCoord: uvTL),
            VideoQuadVertex(position: SIMD2<Float>(right, top), texCoord: uvTR),
        ]
    }

    private enum ColorMatrixKind {
        case bt601
        case bt709
        case bt2020
    }

    private static func yuvUniforms(for pixelBuffer: CVPixelBuffer, fullRange: Bool) -> YuvColorUniforms {
        var kind: ColorMatrixKind = .bt709
        if let attachment = CVBufferCopyAttachment(pixelBuffer, kCVImageBufferYCbCrMatrixKey, nil),
           let matrixStr = attachment as? String {
            if matrixStr == (kCVImageBufferYCbCrMatrix_ITU_R_601_4 as String) {
                kind = .bt601
            } else if matrixStr == (kCVImageBufferYCbCrMatrix_ITU_R_2020 as String) {
                kind = .bt2020
            } else {
                kind = .bt709
            }
        }
        return makeYuvUniforms(matrixKind: kind, fullRange: fullRange)
    }

    private static func makeYuvUniforms(matrixKind: ColorMatrixKind, fullRange: Bool) -> YuvColorUniforms {
        if fullRange {
            let offset = SIMD3<Float>(0.0, -0.5, -0.5)
            switch matrixKind {
            case .bt601:
                return YuvColorUniforms(
                    matrix: simd_float3x3(columns: (
                        SIMD3<Float>(1.0, 1.0, 1.0),
                        SIMD3<Float>(0.0, -0.344136, 1.772),
                        SIMD3<Float>(1.402, -0.714136, 0.0)
                    )),
                    offset: offset
                )
            case .bt2020:
                return YuvColorUniforms(
                    matrix: simd_float3x3(columns: (
                        SIMD3<Float>(1.0, 1.0, 1.0),
                        SIMD3<Float>(0.0, -0.164553, 1.8814),
                        SIMD3<Float>(1.4746, -0.571353, 0.0)
                    )),
                    offset: offset
                )
            case .bt709:
                return YuvColorUniforms(
                    matrix: simd_float3x3(columns: (
                        SIMD3<Float>(1.0, 1.0, 1.0),
                        SIMD3<Float>(0.0, -0.187324, 1.8556),
                        SIMD3<Float>(1.5748, -0.468124, 0.0)
                    )),
                    offset: offset
                )
            }
        } else {
            let offset = SIMD3<Float>(-16.0 / 255.0, -128.0 / 255.0, -128.0 / 255.0)
            let yCol = SIMD3<Float>(1.164384, 1.164384, 1.164384)
            switch matrixKind {
            case .bt601:
                return YuvColorUniforms(
                    matrix: simd_float3x3(columns: (
                        yCol,
                        SIMD3<Float>(0.0, -0.391762, 2.017232),
                        SIMD3<Float>(1.596027, -0.812968, 0.0)
                    )),
                    offset: offset
                )
            case .bt2020:
                return YuvColorUniforms(
                    matrix: simd_float3x3(columns: (
                        yCol,
                        SIMD3<Float>(0.0, -0.187326, 2.141772),
                        SIMD3<Float>(1.678674, -0.650424, 0.0)
                    )),
                    offset: offset
                )
            case .bt709:
                return YuvColorUniforms(
                    matrix: simd_float3x3(columns: (
                        yCol,
                        SIMD3<Float>(0.0, -0.213249, 2.112402),
                        SIMD3<Float>(1.792741, -0.532909, 0.0)
                    )),
                    offset: offset
                )
            }
        }
    }

    private static let metalShaderSource = """
    #include <metal_stdlib>
    using namespace metal;

    struct VideoVertex {
        float2 position;
        float2 texCoord;
    };

    struct VideoVertexOut {
        float4 position [[position]];
        float2 texCoord;
    };

    struct YuvColorUniforms {
        float3x3 matrix;
        float3 offset;
    };

    vertex VideoVertexOut deskpeerVideoVertex(
        uint vid [[vertex_id]],
        constant VideoVertex *vertices [[buffer(0)]]
    ) {
        VideoVertexOut out;
        out.position = float4(vertices[vid].position, 0.0, 1.0);
        out.texCoord = vertices[vid].texCoord;
        return out;
    }

    fragment half4 deskpeerNV12Fragment(
        VideoVertexOut in [[stage_in]],
        texture2d<float, access::sample> lumaTex [[texture(0)]],
        texture2d<float, access::sample> chromaTex [[texture(1)]],
        constant YuvColorUniforms &color [[buffer(0)]]
    ) {
        constexpr sampler linearSampler(
            mag_filter::linear,
            min_filter::linear,
            address::clamp_to_edge
        );
        float y = lumaTex.sample(linearSampler, in.texCoord).r;
        float2 uv = chromaTex.sample(linearSampler, in.texCoord).rg;
        float3 yuv = float3(y, uv.x, uv.y) + color.offset;
        float3 rgb = saturate(color.matrix * yuv);
        return half4(half3(rgb), 1.0h);
    }

    fragment half4 deskpeerI420Fragment(
        VideoVertexOut in [[stage_in]],
        texture2d<float, access::sample> yTex [[texture(0)]],
        texture2d<float, access::sample> uTex [[texture(1)]],
        texture2d<float, access::sample> vTex [[texture(2)]],
        constant YuvColorUniforms &color [[buffer(0)]]
    ) {
        constexpr sampler linearSampler(
            mag_filter::linear,
            min_filter::linear,
            address::clamp_to_edge
        );
        float y = yTex.sample(linearSampler, in.texCoord).r;
        float u = uTex.sample(linearSampler, in.texCoord).r;
        float v = vTex.sample(linearSampler, in.texCoord).r;
        float3 yuv = float3(y, u, v) + color.offset;
        float3 rgb = saturate(color.matrix * yuv);
        return half4(half3(rgb), 1.0h);
    }
    """
}
