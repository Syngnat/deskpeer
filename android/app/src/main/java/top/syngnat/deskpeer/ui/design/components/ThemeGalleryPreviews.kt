package top.syngnat.deskpeer.ui.design.components

import androidx.compose.runtime.Composable
import androidx.compose.ui.tooling.preview.Preview
import top.syngnat.deskpeer.ui.design.DeskPeerThemeStyle

/** Preview-only entry points for the 3 themes × light/dark review matrix. */
@Preview(name = "12T light", widthDp = 390, heightDp = 844)
@Composable
private fun Gallery12TLight() {
    ThemeGallery(DeskPeerThemeStyle.resolve("12t", dark = false))
}

@Preview(name = "12T dark", widthDp = 390, heightDp = 844)
@Composable
private fun Gallery12TDark() {
    ThemeGallery(DeskPeerThemeStyle.resolve("12t", dark = true))
}

@Preview(name = "Minimal light", widthDp = 390, heightDp = 844)
@Composable
private fun GalleryMinimalLight() {
    ThemeGallery(DeskPeerThemeStyle.resolve("minimal", dark = false))
}

@Preview(name = "Minimal dark", widthDp = 390, heightDp = 844)
@Composable
private fun GalleryMinimalDark() {
    ThemeGallery(DeskPeerThemeStyle.resolve("minimal", dark = true))
}

@Preview(name = "N4 light", widthDp = 390, heightDp = 844)
@Composable
private fun GalleryN4Light() {
    ThemeGallery(DeskPeerThemeStyle.resolve("n4", dark = false))
}

@Preview(name = "N4 dark", widthDp = 390, heightDp = 844)
@Composable
private fun GalleryN4Dark() {
    ThemeGallery(DeskPeerThemeStyle.resolve("n4", dark = true))
}
