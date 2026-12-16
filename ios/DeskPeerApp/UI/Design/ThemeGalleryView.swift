import SwiftUI

/// Preview-only gallery. Not wired into navigation; render one instance per
/// theme x appearance to inspect the shared component contract.
struct ThemeGalleryView: View {
    let style: DeskPeerThemeStyle
    var scrollToBottom = false
    var scrollToMiddle = false
    var scrollable = true

    init(
        style: DeskPeerThemeStyle,
        scrollToBottom: Bool = false,
        scrollToMiddle: Bool = false,
        scrollable: Bool = true
    ) {
        self.style = style
        self.scrollToBottom = scrollToBottom
        self.scrollToMiddle = scrollToMiddle
        self.scrollable = scrollable
    }

    init(
        preset: String,
        dark: Bool,
        highContrast: Bool = false,
        scrollToBottom: Bool = false,
        scrollToMiddle: Bool = false,
        scrollable: Bool = true
    ) {
        style = DeskPeerThemeStyle.resolve(
            preset: preset,
            dark: dark,
            highContrast: highContrast
        )
        self.scrollToBottom = scrollToBottom
        self.scrollToMiddle = scrollToMiddle
        self.scrollable = scrollable
    }

    @State private var fieldText = "Alex"
    @State private var searchText = ""
    @State private var passwordText = "secret"
    @State private var segment = 1
    @State private var firstToggle = true
    @State private var secondToggle = false
    @State private var selectedBar = "devices"
    @State private var showModal = true
    @State private var showToast = true

    var body: some View {
        Group {
            if scrollable {
                ScrollViewReader { proxy in
                    ScrollView {
                        galleryContent
                    }
                    .onAppear {
                        guard scrollToBottom || scrollToMiddle else { return }
                        DispatchQueue.main.async {
                            if scrollToMiddle {
                                proxy.scrollTo("gallery-middle", anchor: .top)
                            } else {
                                proxy.scrollTo("gallery-bottom", anchor: .bottom)
                            }
                        }
                    }
                }
            } else {
                galleryContent
            }
        }
        .background(style.colors.canvas.ignoresSafeArea())
        .environment(\.deskPeerThemeStyle, style)
        .environment(\.colorScheme, style.dark ? .dark : .light)
    }

    private var galleryContent: some View {
        // Grouped into <= 8-child blocks for iOS 16 TupleView stack safety (L-166, L-169).
        VStack(alignment: .leading, spacing: style.spacing.xl) {
            Group {
                header
                colorsSection
                buttonsSection
                cardsSection
                fieldsSection.id("gallery-middle")
                segmentedSection
            }
            Group {
                pillsSection
                rowsSection
                barSection
                overlaysSection
                Color.clear.frame(height: 1).id("gallery-bottom")
            }
        }
        .padding(style.spacing.lg)
    }

    private var header: some View {
        VStack(alignment: .leading, spacing: style.spacing.xs) {
            Text("\(style.id.uppercased()) · \(style.dark ? "DARK" : "LIGHT")")
                .deskPeerFont(style.text[.caption].weighted(600))
                .foregroundStyle(style.colors.accent)
            Text("DeskPeer components")
                .deskPeerFont(style.text[.title])
                .foregroundStyle(style.colors.textPrimary)
            Text("Material: \(style.material.rawValue)")
                .deskPeerFont(style.text[.mono])
                .foregroundStyle(style.colors.textMuted)
        }
    }

    private var colorsSection: some View {
        section("Colors") {
            let swatches: [(String, Color)] = [
                ("canvas", style.colors.canvas),
                ("surface", style.colors.surface),
                ("surfaceAlt", style.colors.surfaceAlt),
                ("border", style.colors.border),
                ("accent", style.colors.accent),
                ("accentSoft", style.colors.accentSoft),
                ("danger", style.colors.danger),
                ("success", style.colors.success),
                ("warning", style.colors.warning),
                ("focusRing", style.colors.focusRing),
                ("stageBg", style.colors.stageBg),
                ("videoCanvas", style.colors.videoCanvas),
            ]
            LazyVGrid(columns: Array(repeating: GridItem(.flexible(), spacing: style.spacing.sm), count: 4), spacing: style.spacing.sm) {
                ForEach(swatches, id: \.0) { name, color in
                    VStack(spacing: style.spacing.xs) {
                        RoundedRectangle(cornerRadius: style.radii.sm, style: .continuous)
                            .fill(color)
                            .frame(height: 30)
                            .overlay(
                                RoundedRectangle(cornerRadius: style.radii.sm, style: .continuous)
                                    .stroke(style.colors.border, lineWidth: 1)
                            )
                        Text(name)
                            .deskPeerFont(style.text[.caption])
                            .foregroundStyle(style.colors.textMuted)
                            .lineLimit(1)
                            .minimumScaleFactor(0.7)
                    }
                }
            }
        }
    }

    private var buttonsSection: some View {
        section("Buttons") {
            DeskPeerButton(label: "Primary", icon: "bolt.fill", action: {})
            DeskPeerButton(label: "Secondary", variant: .secondary, icon: "arrow.clockwise", action: {})
            HStack(spacing: style.spacing.sm) {
                DeskPeerButton(label: "Danger", variant: .danger, action: {})
                DeskPeerButton(label: "Delete", variant: .dangerSolid, action: {})
            }
            HStack(spacing: style.spacing.sm) {
                DeskPeerButton(label: "Loading", loading: true, action: {})
                DeskPeerButton(label: "Disabled", disabled: true, action: {})
            }
        }
    }

    private var cardsSection: some View {
        section("Cards") {
            DeskPeerCard {
                Text("Base card")
                    .deskPeerFont(style.text[.body].weighted(600))
                    .foregroundStyle(style.colors.textPrimary)
                Text("Flat fill or ceramic gradient comes from the surface token.")
                    .deskPeerFont(style.text[.caption])
                    .foregroundStyle(style.colors.textSecondary)
            }
            DeskPeerCard(variant: .hero) {
                Text("Hero card")
                    .deskPeerFont(style.text[.title])
                    .foregroundStyle(style.colors.textPrimary)
                Text("Focal surface with theme-specific elevation.")
                    .deskPeerFont(style.text[.body])
                    .foregroundStyle(style.colors.textSecondary)
            }
            DeskPeerCard(variant: .inset) {
                Text("Inset groove")
                    .deskPeerFont(style.text[.mono])
                    .foregroundStyle(style.colors.textMuted)
            }
        }
    }

    private var fieldsSection: some View {
        section("Fields") {
            DeskPeerField(
                value: fieldText,
                label: "Display name",
                placeholder: "Your name",
                icon: "person",
                onChange: { fieldText = $0 }
            )
            DeskPeerField(
                value: passwordText,
                label: "Password",
                placeholder: "Password",
                icon: "lock",
                password: true,
                onChange: { passwordText = $0 },
                onSubmit: {}
            )
            DeskPeerField(
                value: searchText,
                label: "Search",
                placeholder: "Device code",
                icon: "magnifyingglass",
                onChange: { searchText = $0 }
            )
            DeskPeerField(
                value: "",
                label: "Disabled",
                placeholder: "Unavailable",
                icon: "slash.circle",
                disabled: true
            )
            DeskPeerField(
                value: "",
                label: "Server",
                placeholder: "signal.example.com",
                icon: "network",
                error: "Server address is required",
                onChange: { _ in }
            )
        }
    }

    private var segmentedSection: some View {
        section("Segmented") {
            DeskPeerSegmented(
                items: [
                    DeskPeerSegmentItem("All", icon: "square.grid.2x2", badge: "12"),
                    DeskPeerSegmentItem("Online", icon: "bolt.horizontal"),
                    DeskPeerSegmentItem("Favorites", icon: "star", disabled: true),
                ],
                selected: segment,
                onSelect: { segment = $0 }
            )
        }
    }

    private var pillsSection: some View {
        section("Status pills") {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: style.spacing.sm) {
                    ForEach(DeskPeerTone.allCases, id: \.rawValue) { tone in
                        DeskPeerStatusPill(label: tone.rawValue.capitalized, tone: tone)
                    }
                }
            }
        }
    }

    private var rowsSection: some View {
        section("Rows") {
            DeskPeerMenuRow(label: "Devices", icon: "desktopcomputer", active: true, action: {})
            DeskPeerMenuRow(label: "Assist", icon: "qrcode.viewfinder", shortcut: "⌘A", action: {})
            DeskPeerMenuRow(label: "Remove", icon: "trash", danger: true, action: {})
            DeskPeerMenuRow(label: "Locked", icon: "lock", disabled: true, action: {})
            DeskPeerListRow(
                icon: "desktopcomputer",
                title: "Studio Mac",
                subtitle: "macOS · 482 113 907",
                status: "Online",
                statusTone: .success,
                trailingIcon: "chevron.right",
                selected: true,
                action: {}
            )
            DeskPeerListRow(
                icon: "iphone",
                title: "Travel iPhone",
                subtitle: "iOS · offline",
                status: "Offline",
                statusTone: .neutral,
                action: {}
            )
            DeskPeerToggleRow(isOn: $firstToggle, title: "Haptics", subtitle: "Vibrate on touch gestures")
            DeskPeerToggleRow(isOn: $secondToggle, title: "Sharp text", subtitle: "4:4:4 chroma for text", disabled: true)
        }
    }

    private var barSection: some View {
        section("Bottom bar") {
            DeskPeerBottomBarView(
                items: [
                    DeskPeerBarItem(id: "devices", label: "Devices", icon: "desktopcomputer"),
                    DeskPeerBarItem(id: "assist", label: "Assist", icon: "qrcode.viewfinder", badge: "2"),
                    DeskPeerBarItem(id: "settings", label: "Settings", icon: "gearshape"),
                ],
                selected: selectedBar,
                onSelect: { selectedBar = $0 }
            )
        }
    }

    private var overlaysSection: some View {
        section("Toast & modal") {
            if showToast {
                DeskPeerToast(message: "Copied to clipboard", tone: .success)
                    .frame(maxWidth: .infinity)
            }
            ZStack {
                if showModal {
                    DeskPeerModal(
                        title: "Connect to Studio Mac",
                        onDismiss: { showModal = false },
                        actions: [
                            DeskPeerModalAction("Cancel", variant: .secondary) { showModal = false },
                            DeskPeerModalAction("Connect") {},
                        ]
                    ) {
                        DeskPeerField(
                            value: passwordText,
                            label: "PIN",
                            placeholder: "6-digit code",
                            password: true,
                            onChange: { passwordText = $0 }
                        )
                    }
                } else {
                    DeskPeerButton(label: "Show modal", action: { showModal = true })
                }
            }
            .frame(height: 360)
            .clipped()
        }
    }

    private func section<Content: View>(
        _ title: String,
        @ViewBuilder content: () -> Content
    ) -> some View {
        VStack(alignment: .leading, spacing: style.spacing.sm) {
            Text(title.uppercased())
                .deskPeerFont(style.text[.caption].weighted(600))
                .foregroundStyle(style.colors.textMuted)
            content()
        }
    }
}
