import DeskPeerCore
import SwiftUI

private final class N4MarkdownAttributedStringCache: @unchecked Sendable {
    static let shared = N4MarkdownAttributedStringCache()

    private struct Key: Hashable {
        let raw: String
        let dark: Bool
        let colorRole: UInt8
        let fontDeciPt: Int
        let bold: Bool
    }

    private let lock = NSLock()
    private var entries: [Key: AttributedString] = [:]
    private var order: [Key] = []
    private let maxEntries = 256

    func getOrBuild(
        raw: String,
        dark: Bool,
        colorRole: UInt8,
        fontSize: CGFloat,
        bold: Bool,
        builder: () -> AttributedString
    ) -> AttributedString {
        let key = Key(raw: raw, dark: dark, colorRole: colorRole, fontDeciPt: Int((fontSize * 10).rounded()), bold: bold)
        lock.lock()
        if let cached = entries[key] {
            lock.unlock()
            return cached
        }
        lock.unlock()

        let built = builder()
        lock.lock()
        if entries[key] == nil {
            entries[key] = built
            order.append(key)
            while order.count > maxEntries {
                let evicted = order.removeFirst()
                entries.removeValue(forKey: evicted)
            }
        }
        lock.unlock()
        return built
    }
}

struct N4AgentMarkdownView: View {
    @Environment(\.n4Palette) private var n4
    let markdown: String

    var body: some View {
        let blocks = AgentMarkdownCache.shared.parseBlocks(markdown)
        if !blocks.isEmpty {
            VStack(alignment: .leading, spacing: 6) {
                ForEach(Array(blocks.enumerated()), id: \.offset) { _, block in
                    renderBlock(block)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    @ViewBuilder
    private func renderBlock(_ block: AgentMarkdownBlock) -> some View {
        switch block {
        case .paragraph(let text):
            richText(text, baseColor: n4.stageText, fontSize: N4TokensGen.textBase, baseWeight: .regular)
        case .heading(let level, let text):
            let size: CGFloat = {
                switch level {
                case 1: return N4TokensGen.textLg
                case 2: return N4TokensGen.textMd
                case 3: return 15
                default: return N4TokensGen.textBase
                }
            }()
            richText(text, baseColor: n4.stageText, fontSize: size, baseWeight: .bold)
                .padding(.top, 4)
                .padding(.bottom, 1)
        case .horizontalRule:
            Rectangle()
                .fill(n4.stageBorder)
                .frame(height: 1)
                .padding(.vertical, 4)
        case .codeBlock(let language, let code):
            N4AgentCodeBlockCard(language: language, code: code)
        case .blockquote(let text):
            blockquoteView(text)
        case .bulletItem(let indent, let text):
            listItemRow(
                indent: indent,
                marker: indent % 2 == 1 ? "◦" : "•",
                markerColor: indent % 2 == 1 ? n4.stageMuted : n4.stageAccent,
                text: text
            )
        case .orderedItem(let indent, let marker, let text):
            listItemRow(
                indent: indent,
                marker: marker,
                markerColor: n4.stageMuted,
                text: text
            )
        case .taskItem(let indent, let checked, let text):
            listItemRow(
                indent: indent,
                marker: checked ? "☑" : "☐",
                markerColor: checked ? n4.stageAccent : n4.stageMuted,
                text: text
            )
        case .table(let headers, let aligns, let rows):
            tableView(headers: headers, aligns: aligns, rows: rows)
        }
    }

    private func listItemRow(indent: Int, marker: String, markerColor: Color, text: String) -> some View {
        HStack(alignment: .top, spacing: 6) {
            Text(marker)
                .font(.system(size: N4TokensGen.textBase, weight: .semibold))
                .foregroundStyle(markerColor)
                .frame(minWidth: 14, alignment: .leading)
            richText(text, baseColor: n4.stageText, fontSize: N4TokensGen.textBase, baseWeight: .regular)
        }
        .padding(.leading, CGFloat(indent * 14))
    }

    private func blockquoteView(_ text: String) -> some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
        return HStack(alignment: .top, spacing: 8) {
            RoundedRectangle(cornerRadius: 2, style: .continuous)
                .fill(n4.stageAccent)
                .frame(width: 3)
            richText(text, baseColor: n4.stageMuted, fontSize: N4TokensGen.textBase, baseWeight: .regular)
        }
        .fixedSize(horizontal: false, vertical: true)
        .padding(.horizontal, N4TokensGen.spaceS2)
        .padding(.vertical, 6)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(n4.stageRaised, in: shape)
    }

    @ViewBuilder
    private func tableView(headers: [String], aligns: [String], rows: [[String]]) -> some View {
        if !headers.isEmpty {
            let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
            ScrollView(.horizontal, showsIndicators: true) {
                VStack(alignment: .leading, spacing: 0) {
                    HStack(alignment: .top, spacing: 12) {
                        ForEach(Array(headers.enumerated()), id: \.offset) { col, header in
                            let align = col < aligns.count ? aligns[col] : "left"
                            richText(
                                header,
                                baseColor: n4.stageText,
                                fontSize: N4TokensGen.textSm,
                                baseWeight: .semibold,
                                alignment: textAlignment(for: align)
                            )
                            .frame(minWidth: 84, maxWidth: 200, alignment: frameAlignment(for: align))
                        }
                    }
                    .padding(.horizontal, 10)
                    .padding(.vertical, 6)
                    .background(n4.stageRaised)

                    ForEach(Array(rows.enumerated()), id: \.offset) { rowIdx, row in
                        Rectangle()
                            .fill(n4.stageBorder)
                            .frame(height: 1)
                        HStack(alignment: .top, spacing: 12) {
                            ForEach(Array(row.enumerated()), id: \.offset) { col, cell in
                                let align = col < aligns.count ? aligns[col] : "left"
                                richText(
                                    cell,
                                    baseColor: n4.stageText,
                                    fontSize: N4TokensGen.textSm,
                                    baseWeight: .regular,
                                    alignment: textAlignment(for: align)
                                )
                                .frame(minWidth: 84, maxWidth: 200, alignment: frameAlignment(for: align))
                            }
                        }
                        .padding(.horizontal, 10)
                        .padding(.vertical, 6)
                        .background(rowIdx % 2 == 1 ? n4.stageRaised : n4.stageSurface)
                    }
                }
                .clipShape(shape)
                .overlay(shape.strokeBorder(n4.stageBorder, lineWidth: 1))
            }
        }
    }

    private func richText(
        _ raw: String,
        baseColor: Color,
        fontSize: CGFloat,
        baseWeight: Font.Weight,
        alignment: TextAlignment = .leading
    ) -> some View {
        Text(buildAttributedString(raw, baseColor: baseColor, fontSize: fontSize, baseWeight: baseWeight))
            .lineSpacing(3)
            .multilineTextAlignment(alignment)
            .textSelection(.enabled)
            .frame(maxWidth: .infinity, alignment: frameAlignment(forText: alignment))
    }

    private func buildAttributedString(
        _ raw: String,
        baseColor: Color,
        fontSize: CGFloat,
        baseWeight: Font.Weight
    ) -> AttributedString {
        let isMuted = baseColor == n4.stageMuted
        let isBold = baseWeight == .bold || baseWeight == .semibold
        return N4MarkdownAttributedStringCache.shared.getOrBuild(
            raw: raw,
            dark: n4.dark,
            colorRole: isMuted ? 1 : 0,
            fontSize: fontSize,
            bold: isBold
        ) {
            var combined = AttributedString()
            let spans = AgentMarkdownParser.parseInline(raw)
            for sp in spans {
                var part = AttributedString(sp.text)
                let weight: Font.Weight = sp.bold ? .bold : baseWeight
                if sp.code {
                    var font = Font.system(size: max(11, fontSize - 1), weight: weight, design: .monospaced)
                    if sp.italic { font = font.italic() }
                    part.font = font
                    part.foregroundColor = n4.stageText
                    part.backgroundColor = n4.stageRaised
                    if sp.strike { part.strikethroughStyle = .single }
                } else {
                    var font = Font.system(size: fontSize, weight: weight)
                    if sp.italic { font = font.italic() }
                    part.font = font
                    if let urlStr = sp.linkURL {
                        part.foregroundColor = n4.stageAccent
                        part.underlineStyle = .single
                        if let url = URL(string: urlStr) {
                            part.link = url
                        }
                    } else if sp.strike {
                        part.foregroundColor = n4.stageMuted
                        part.strikethroughStyle = .single
                    } else {
                        part.foregroundColor = baseColor
                    }
                }
                combined.append(part)
            }
            return combined
        }
    }

    private func textAlignment(for align: String) -> TextAlignment {
        switch align {
        case "center": return .center
        case "right": return .trailing
        default: return .leading
        }
    }

    private func frameAlignment(for align: String) -> Alignment {
        switch align {
        case "center": return .center
        case "right": return .trailing
        default: return .leading
        }
    }

    private func frameAlignment(forText align: TextAlignment) -> Alignment {
        switch align {
        case .center: return .center
        case .trailing: return .trailing
        default: return .leading
        }
    }
}
