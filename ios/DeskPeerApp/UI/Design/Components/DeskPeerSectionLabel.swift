import SwiftUI

/// Section heading shared by themed pages. Typography, muted color and the
/// leading/bottom breathing room come from the resolved theme recipe.
struct DeskPeerSectionLabel: View {
    @Environment(\.deskPeerThemeStyle) private var theme

    let text: String

    private var recipe: DeskPeerSectionLabelRecipe {
        theme.recipes.sectionLabel
    }

    var body: some View {
        Text(text)
            .deskPeerFont(theme.text[recipe.textRole].weighted(recipe.fontWeight))
            .foregroundStyle(theme.foreground(recipe.foreground))
            .lineLimit(1)
            .padding(.leading, recipe.leadingPadding)
            .padding(.bottom, recipe.bottomPadding)
    }
}
