package top.syngnat.deskpeer.ui.design

import androidx.compose.runtime.Immutable
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.ui.design.components.ButtonLoadingMode
import top.syngnat.deskpeer.ui.design.components.ButtonVariant
import top.syngnat.deskpeer.ui.design.components.SliderStyle
import top.syngnat.deskpeer.ui.design.components.SliderVariant
import top.syngnat.deskpeer.ui.design.components.ToggleVariant

/**
 * Defaults a theme feeds into the shared button. Null fields fall back to the
 * component's own geometry, so flat themes keep their existing look without
 * spelling every value out.
 */
@Immutable
data class ButtonRecipe(
    val height: Dp? = null,
    val minHeight: Dp? = null,
    val paddingHorizontal: Dp? = null,
    val paddingVertical: Dp? = null,
    val textStyle: TextStyleRole? = null,
    val radius: Dp? = null,
    val surface: SurfaceStyle? = null,
    val disabledSurface: SurfaceStyle? = null,
    val foreground: Color? = null,
    val disabledForeground: Color? = null,
    val iconTint: Color? = null,
    val disabledFillAlpha: Float? = null,
    val iconSize: Dp? = null,
    val gap: Dp? = null,
    val loadingSize: Dp? = null,
    val loadingMode: ButtonLoadingMode? = null,
    val fullWidth: Boolean = false,
    val disabledAlpha: Float? = null,
    val focusRing: Boolean? = null,
    val pressScale: Float? = null,
    val pressDip: Dp? = null,
    val pressStiffness: Float? = null,
    val hapticOnClick: Boolean = false,
    val pressedShadows: List<ShadowStyle> = emptyList(),
    val hideShadowsWhenDisabled: Boolean = false,
)

/** Recipe for the shared section heading. */
@Immutable
data class SectionLabelRecipe(
    val textStyle: TextStyleRole? = null,
    val paddingStart: Dp = 4.dp,
    val paddingBottom: Dp? = null,
)

/** Recipe for the base shared card; Hero/Inset keep their semantic defaults. */
@Immutable
data class CardRecipe(
    val padding: Dp? = null,
    val gap: Dp? = null,
    val radius: Dp? = null,
    val fill: Color? = null,
    val borderColor: Color? = null,
    val fillWidth: Boolean? = null,
    val showRipple: Boolean? = null,
    val showFocusRing: Boolean? = null,
    val animateContent: Boolean = false,
    val contentStiffness: Float? = null,
)

/** Recipe for the shared status pill; colors stay per call site. */
@Immutable
data class StatusPillRecipe(
    val horizontalPadding: Dp? = null,
    val verticalPadding: Dp? = null,
    val dotSpacing: Dp? = null,
    val dotSize: Dp? = null,
    val labelWeight: FontWeight? = null,
    val labelLineHeight: TextUnit? = null,
    val labelSoftWrap: Boolean? = null,
    val borderForegroundAlpha: Float? = null,
    val tintBackgroundAlpha: Float? = null,
    val tintBorderAlpha: Float? = null,
)

/** Recipe for the shared segmented control. */
@Immutable
data class SegmentedRecipe(
    val height: Dp? = null,
    val fullWidth: Boolean = true,
    val inactiveColor: Color? = null,
    val selectionStiffness: Float? = null,
    val hapticOnSelect: Boolean = false,
)

/** Recipe for the shared text field. */
@Immutable
data class FieldRecipe(
    val outlined: Boolean = false,
    val outlinedRadius: Dp? = null,
    val minHeight: Dp? = null,
    val labelGap: Dp? = null,
    val labelPaddingStart: Dp? = null,
    val textStyle: TextStyleRole? = null,
    val placeholderStyle: TextStyleRole? = null,
    val contentPaddingHorizontal: Dp? = null,
    val contentPaddingVertical: Dp? = null,
    val errorBorderWidth: Dp? = null,
    val disabledTextColor: Color? = null,
    val focusedSurface: SurfaceStyle? = null,
    val placeholderFromLabel: Boolean = false,
    val blankLabelAsNull: Boolean = false,
)

/** Recipe for the shared toggle switch. */
@Immutable
data class ToggleSwitchRecipe(
    val onSurface: SurfaceStyle? = null,
    val offSurface: SurfaceStyle? = null,
    val knobOnColor: Color? = null,
    val knobOffColor: Color? = null,
    val knobBorderOnColor: Color? = null,
    val knobBorderOffColor: Color? = null,
    val knobShadow: ShadowStyle? = null,
    val trackStiffness: Float? = null,
    val colorDurationMillis: Int? = null,
    val reducedColorDurationMillis: Int? = null,
    val disabledAlpha: Float? = null,
    val focusRing: Boolean? = null,
    val hapticOnToggle: Boolean = false,
)

/** Recipe for the shared toggle row shell; switch styling comes from [ToggleSwitchRecipe]. */
@Immutable
data class ToggleRowRecipe(
    val showSurface: Boolean? = null,
    val paddingHorizontal: Dp? = null,
    val titleStyle: TextStyleRole? = null,
    val subtitleStyle: TextStyleRole? = null,
    val switchVariant: ToggleVariant = ToggleVariant.Standard,
)

/** Recipe for the shared slider. */
@Immutable
data class SliderRecipe(
    val style: SliderStyle? = null,
    val thumbStiffness: Float? = null,
)

/** Recipe for the shared selectable chip. */
@Immutable
data class ChipRecipe(
    val minHeight: Dp? = null,
    val paddingHorizontal: Dp? = null,
    val paddingVertical: Dp? = null,
    val textStyle: TextStyleRole? = null,
    val borderWidth: Dp? = null,
    val radius: Dp? = null,
    val selectedFill: Color? = null,
    val selectedBorder: Color? = null,
    val selectedForeground: Color? = null,
    val unselectedFill: Color? = null,
    val unselectedBorder: Color? = null,
    val unselectedForeground: Color? = null,
)

/** Recipe for the shared bottom navigation bar. */
@Immutable
data class BottomBarRecipe(
    val floating: Boolean = false,
    val height: Dp? = null,
    val containerStyle: SurfaceStyle? = null,
    val thumbStyle: SurfaceStyle? = null,
    val containerColor: Color? = null,
    val dividerColor: Color? = null,
    val selectedColor: Color? = null,
    val inactiveColor: Color? = null,
    val iconSize: Dp? = null,
    val labelStyle: TextStyleRole? = null,
    val selectedLabelWeight: FontWeight? = null,
    val unselectedLabelWeight: FontWeight? = null,
    val itemMinHeight: Dp? = null,
    val itemPaddingVertical: Dp? = null,
    val itemPaddingTop: Dp? = null,
    val itemPaddingBottom: Dp? = null,
    val itemPaddingHorizontal: Dp? = null,
    val itemSpacing: Dp? = null,
    val iconLabelGap: Dp? = null,
    val itemRipple: Boolean = false,
    val itemRadius: Dp? = null,
    val contentPadding: Dp? = null,
    val horizontalPadding: Dp? = null,
    val verticalPadding: Dp? = null,
    val showDivider: Boolean? = null,
    val showThumb: Boolean? = null,
    val selectionIndicator: Boolean = false,
    val indicatorWidth: Dp? = null,
    val indicatorHeight: Dp? = null,
    val indicatorOffsetY: Dp? = null,
    val indicatorColor: Color? = null,
    val selectionStiffness: Float? = null,
    val hapticOnSelect: Boolean = false,
)

/** Component-level recipes resolved by the active [ThemeStyle]. */
@Immutable
data class ThemeComponentRecipes(
    val buttonPrimary: ButtonRecipe = ButtonRecipe(),
    val buttonSecondary: ButtonRecipe = ButtonRecipe(),
    val buttonDanger: ButtonRecipe = ButtonRecipe(),
    val buttonDangerSolid: ButtonRecipe = ButtonRecipe(),
    val cardBase: CardRecipe = CardRecipe(),
    val sectionLabel: SectionLabelRecipe = SectionLabelRecipe(),
    val statusPill: StatusPillRecipe = StatusPillRecipe(),
    val segmented: SegmentedRecipe = SegmentedRecipe(),
    val field: FieldRecipe = FieldRecipe(),
    val toggleSwitch: ToggleSwitchRecipe = ToggleSwitchRecipe(),
    val toggleSwitchStage: ToggleSwitchRecipe = ToggleSwitchRecipe(),
    val toggleRow: ToggleRowRecipe = ToggleRowRecipe(),
    val slider: SliderRecipe = SliderRecipe(),
    val sliderStage: SliderRecipe = SliderRecipe(),
    val chip: ChipRecipe = ChipRecipe(),
    val bottomBar: BottomBarRecipe = BottomBarRecipe(),
) {
    fun button(variant: ButtonVariant): ButtonRecipe = when (variant) {
        ButtonVariant.Primary -> buttonPrimary
        ButtonVariant.Secondary -> buttonSecondary
        ButtonVariant.Danger -> buttonDanger
        ButtonVariant.DangerSolid -> buttonDangerSolid
    }

    fun toggle(variant: ToggleVariant): ToggleSwitchRecipe = when (variant) {
        ToggleVariant.Standard -> toggleSwitch
        ToggleVariant.Stage -> toggleSwitchStage
    }

    fun slider(variant: SliderVariant): SliderRecipe = when (variant) {
        SliderVariant.Standard -> slider
        SliderVariant.Stage -> sliderStage
    }
}
