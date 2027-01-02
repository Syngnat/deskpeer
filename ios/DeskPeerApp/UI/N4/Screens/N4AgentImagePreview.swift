import DeskPeerCore
import Foundation
import ImageIO
import SwiftUI
import UIKit

final class AgentAttachmentPreviewStore: @unchecked Sendable {
    static let shared = AgentAttachmentPreviewStore()
    static let maxCacheBytes = 32 * 1024 * 1024

    private let cache = AgentByteBoundedCache<UIImage>(
        maxBytes: AgentAttachmentPreviewStore.maxCacheBytes,
        maxEntries: 96
    )

    func put(id: String, data: Data) {
        let key = id.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !key.isEmpty, !data.isEmpty, data.count <= Self.maxCacheBytes else { return }
        guard let decoded = Self.decodePreviewImage(from: data, maxDimensionPx: 1920) else { return }
        let cost = Self.estimatedByteCost(dataCount: data.count, image: decoded)
        cache.put(id: key, byteCost: min(Self.maxCacheBytes, cost), value: decoded)
    }

    func image(for id: String) -> UIImage? {
        cache.value(for: id)
    }

    func image(forArtifactId id: String, data: Data) -> UIImage? {
        let key = "art:\(id.trimmingCharacters(in: .whitespacesAndNewlines))"
        if let existing = cache.value(for: key) {
            return existing
        }
        guard !data.isEmpty else { return nil }
        guard let decoded = Self.decodePreviewImage(from: data, maxDimensionPx: 1920) else { return nil }
        let cost = Self.estimatedByteCost(dataCount: data.count, image: decoded)
        if cost <= Self.maxCacheBytes {
            cache.put(id: key, byteCost: cost, value: decoded)
        }
        return decoded
    }

    func clear() {
        cache.clear()
    }

    private static func estimatedByteCost(dataCount: Int, image: UIImage) -> Int {
        if let cg = image.cgImage {
            return max(dataCount, cg.bytesPerRow * cg.height)
        }
        let pxW = Int(image.size.width * image.scale)
        let pxH = Int(image.size.height * image.scale)
        return max(dataCount, max(1, pxW * pxH * 4))
    }

    private static func decodePreviewImage(from data: Data, maxDimensionPx: Int) -> UIImage? {
        if let source = CGImageSourceCreateWithData(data as CFData, nil) {
            let opts: [CFString: Any] = [
                kCGImageSourceCreateThumbnailFromImageAlways: true,
                kCGImageSourceShouldCacheImmediately: true,
                kCGImageSourceCreateThumbnailWithTransform: true,
                kCGImageSourceThumbnailMaxPixelSize: maxDimensionPx,
            ]
            if let cgImg = CGImageSourceCreateThumbnailAtIndex(source, 0, opts as CFDictionary) {
                return UIImage(cgImage: cgImg)
            }
        }
        return UIImage(data: data)
    }
}

struct AgentImagePreviewItem: Identifiable {
    let id: String
    let name: String
    let image: UIImage
}

struct N4AgentImageLightboxSheet: View {
    @Environment(\.n4Palette) private var n4
    @Environment(\.dismiss) private var dismiss
    let item: AgentImagePreviewItem

    var body: some View {
        NavigationStack {
            ZStack {
                n4.stageBg.ignoresSafeArea()
                Image(uiImage: item.image)
                    .resizable()
                    .scaledToFit()
                    .padding(16)
            }
            .navigationTitle(item.name)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .navigationBarTrailing) {
                    Button(L10n.t("关闭")) {
                        dismiss()
                    }
                }
            }
        }
    }
}
