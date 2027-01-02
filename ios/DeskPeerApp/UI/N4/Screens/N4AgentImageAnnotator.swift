import DeskPeerCore
import SwiftUI
import UIKit

struct N4AgentPendingImageAnnotation: Identifiable {
    let id = UUID()
    let image: UIImage
    let fileName: String
    let mimeType: String
}

private struct AnnotationStroke: Identifiable {
    let id = UUID()
    var points: [CGPoint]
    let color: Color
    let uiColor: UIColor
    let isCircle: Bool
}

struct N4AgentImageAnnotator: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.n4Palette) private var n4
    let pending: N4AgentPendingImageAnnotation
    let onComplete: (Data, String, String) -> Void

    @State private var strokes: [AnnotationStroke] = []
    @State private var activeStroke: AnnotationStroke? = nil
    @State private var isCircleMode: Bool = false
    @State private var colorIndex: Int = 0
    @State private var canvasSize: CGSize = .zero

    private var colorOptions: [(label: String, color: Color, uiColor: UIColor)] {
        [
            (L10n.t("红"), n4.stageDanger, UIColor.systemRed),
            (L10n.t("黄"), n4.stageWarning, UIColor.systemYellow),
            (L10n.t("青"), n4.stageAccent, UIColor.systemTeal),
            (L10n.t("绿"), n4.stageSuccess, UIColor.systemGreen),
        ]
    }

    var body: some View {
        NavigationStack {
            VStack(spacing: 0) {
                toolStrip
                GeometryReader { geo in
                    let fitted = fittedRect(imageSize: pending.image.size, container: geo.size)
                    ZStack {
                        n4.stageBg
                        Image(uiImage: pending.image)
                            .resizable()
                            .aspectRatio(contentMode: .fit)
                            .frame(width: fitted.width, height: fitted.height)
                            .overlay {
                                Canvas { context, _ in
                                    for stroke in strokes {
                                        draw(stroke, in: &context)
                                    }
                                    if let activeStroke {
                                        draw(activeStroke, in: &context)
                                    }
                                }
                                .gesture(
                                    DragGesture(minimumDistance: 0)
                                        .onChanged { value in
                                            let opt = colorOptions[colorIndex]
                                            if activeStroke == nil {
                                                activeStroke = AnnotationStroke(
                                                    points: [value.location],
                                                    color: opt.color,
                                                    uiColor: opt.uiColor,
                                                    isCircle: isCircleMode
                                                )
                                            } else {
                                                activeStroke?.points.append(value.location)
                                            }
                                        }
                                        .onEnded { _ in
                                            if let finished = activeStroke {
                                                strokes.append(finished)
                                            }
                                            activeStroke = nil
                                        }
                                )
                            }
                            .onAppear { canvasSize = fitted.size }
                            .onChange(of: geo.size) { newSize in
                                canvasSize = fittedRect(imageSize: pending.image.size, container: newSize).size
                            }
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                }
            }
            .background(n4.stageBg.ignoresSafeArea())
            .navigationTitle(L10n.t("图片标注"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(L10n.t("取消")) { dismiss() }
                        .foregroundStyle(n4.stageText)
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button(L10n.t("发送附件")) {
                        exportAndComplete()
                    }
                    .font(.system(size: N4TokensGen.textSm, weight: .bold))
                    .foregroundStyle(n4.stageAccent)
                }
            }
        }
        .preferredColorScheme(.dark)
    }

    private var toolStrip: some View {
        HStack(spacing: N4TokensGen.spaceS2) {
            ForEach(Array(colorOptions.enumerated()), id: \.offset) { idx, opt in
                Button {
                    colorIndex = idx
                } label: {
                    Circle()
                        .fill(opt.color)
                        .frame(width: 22, height: 22)
                        .overlay(Circle().strokeBorder(colorIndex == idx ? n4.stageText : Color.clear, lineWidth: 2))
                }
                .buttonStyle(.plain)
            }
            Divider().frame(height: 18)
            Button {
                isCircleMode.toggle()
            } label: {
                HStack(spacing: 4) {
                    Image(systemName: isCircleMode ? "circle" : "pencil.tip")
                        .font(.system(size: 12, weight: .semibold))
                    Text(isCircleMode ? L10n.t("圆圈") : L10n.t("画笔"))
                        .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                }
                .foregroundStyle(n4.stageText)
                .padding(.horizontal, 10)
                .padding(.vertical, 5)
                .background(n4.stageRaised, in: Capsule())
            }
            .buttonStyle(.plain)

            Spacer()

            Button {
                if !strokes.isEmpty { strokes.removeLast() }
            } label: {
                Image(systemName: "arrow.uturn.backward")
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundStyle(strokes.isEmpty ? n4.stageMuted : n4.stageText)
                    .frame(width: 30, height: 30)
            }
            .buttonStyle(.plain)
            .disabled(strokes.isEmpty)

            Button {
                strokes.removeAll()
            } label: {
                Text(L10n.t("清除"))
                    .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                    .foregroundStyle(strokes.isEmpty ? n4.stageMuted : n4.stageDanger)
            }
            .buttonStyle(.plain)
            .disabled(strokes.isEmpty)
        }
        .padding(.horizontal, N4TokensGen.spaceS3)
        .padding(.vertical, 8)
        .background(n4.stageSurface)
        .overlay(alignment: .bottom) { Rectangle().fill(n4.stageBorder).frame(height: 1) }
    }

    private func draw(_ stroke: AnnotationStroke, in context: inout GraphicsContext) {
        guard let first = stroke.points.first else { return }
        var path = Path()
        if stroke.isCircle, let last = stroke.points.last {
            let rect = CGRect(
                x: min(first.x, last.x),
                y: min(first.y, last.y),
                width: abs(last.x - first.x),
                height: abs(last.y - first.y)
            )
            path.addEllipse(in: rect)
        } else {
            path.move(to: first)
            for pt in stroke.points.dropFirst() {
                path.addLine(to: pt)
            }
        }
        context.stroke(path, with: .color(stroke.color), style: StrokeStyle(lineWidth: 3.5, lineCap: .round, lineJoin: .round))
    }

    private func fittedRect(imageSize: CGSize, container: CGSize) -> CGRect {
        guard imageSize.width > 0, imageSize.height > 0, container.width > 0, container.height > 0 else {
            return CGRect(origin: .zero, size: container)
        }
        let scale = min(container.width / imageSize.width, container.height / imageSize.height)
        let w = imageSize.width * scale
        let h = imageSize.height * scale
        return CGRect(x: (container.width - w) / 2, y: (container.height - h) / 2, width: w, height: h)
    }

    private func exportAndComplete() {
        let img = pending.image
        let outData: Data
        if strokes.isEmpty || canvasSize.width <= 0 || canvasSize.height <= 0 {
            outData = img.pngData() ?? img.jpegData(compressionQuality: 0.9) ?? Data()
        } else {
            let renderer = UIGraphicsImageRenderer(size: img.size)
            let sx = img.size.width / canvasSize.width
            let sy = img.size.height / canvasSize.height
            let rendered = renderer.image { ctx in
                img.draw(in: CGRect(origin: .zero, size: img.size))
                let cg = ctx.cgContext
                cg.setLineCap(.round)
                cg.setLineJoin(.round)
                cg.setLineWidth(max(3.5, 3.5 * min(sx, sy)))
                for stroke in strokes {
                    guard let first = stroke.points.first else { continue }
                    cg.setStrokeColor(stroke.uiColor.cgColor)
                    if stroke.isCircle, let last = stroke.points.last {
                        let rect = CGRect(
                            x: min(first.x, last.x) * sx,
                            y: min(first.y, last.y) * sy,
                            width: abs(last.x - first.x) * sx,
                            height: abs(last.y - first.y) * sy
                        )
                        cg.strokeEllipse(in: rect)
                    } else {
                        cg.beginPath()
                        cg.move(to: CGPoint(x: first.x * sx, y: first.y * sy))
                        for pt in stroke.points.dropFirst() {
                            cg.addLine(to: CGPoint(x: pt.x * sx, y: pt.y * sy))
                        }
                        cg.strokePath()
                    }
                }
            }
            outData = rendered.jpegData(compressionQuality: 0.9) ?? rendered.pngData() ?? Data()
        }
        onComplete(outData, pending.fileName, pending.mimeType)
        dismiss()
    }
}
