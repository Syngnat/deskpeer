import Foundation
import SwiftUI
import UIKit

final class AgentAttachmentPreviewStore: @unchecked Sendable {
    static let shared = AgentAttachmentPreviewStore()

    private let lock = NSLock()
    private var dataById: [String: Data] = [:]
    private var order: [String] = []
    private let maxEntries = 32

    func put(id: String, data: Data) {
        let key = id.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !key.isEmpty, !data.isEmpty else { return }
        lock.lock()
        defer { lock.unlock() }
        dataById[key] = data
        order.removeAll { $0 == key }
        order.append(key)
        while order.count > maxEntries {
            let evicted = order.removeFirst()
            dataById.removeValue(forKey: evicted)
        }
    }

    func image(for id: String) -> UIImage? {
        let key = id.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !key.isEmpty else { return nil }
        lock.lock()
        let raw = dataById[key]
        lock.unlock()
        guard let raw else { return nil }
        return UIImage(data: raw)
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
