package top.syngnat.deskpeer.ui.design.components

import androidx.compose.foundation.border
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.ui.design.SurfaceRole
import top.syngnat.deskpeer.ui.design.SurfaceStyle
import top.syngnat.deskpeer.ui.design.TextStyleRole as DesignTextStyle
import top.syngnat.deskpeer.ui.design.ThemeStyle

@Composable
internal fun GrooveField(
    value: String,
    onChange: (String) -> Unit,
    theme: ThemeStyle,
    modifier: Modifier,
    label: String?,
    placeholder: String?,
    icon: ImageVector?,
    password: Boolean,
    error: String?,
    hasError: Boolean,
    disabled: Boolean,
    onSubmit: (() -> Unit)?,
    minHeight: Dp?,
    singleLine: Boolean,
    minLines: Int,
    maxLines: Int,
    visualTransformation: VisualTransformation,
    keyboardOptions: KeyboardOptions?,
    keyboardActions: KeyboardActions?,
    trailingIcon: (@Composable () -> Unit)?,
    textStyle: DesignTextStyle?,
    placeholderStyle: DesignTextStyle?,
    labelStyle: DesignTextStyle?,
    labelGap: Dp?,
    labelPaddingStart: Dp?,
    contentPaddingHorizontal: Dp?,
    contentPaddingVertical: Dp?,
    errorBorderWidth: Dp?,
    disabledTextColor: androidx.compose.ui.graphics.Color?,
    focusedSurface: SurfaceStyle?,
) {
    val recipe = theme.components.field
    val surface = theme.surface(SurfaceRole.Groove)
    val body = theme.text.body
    val caption = theme.text.caption
    val isError = hasError || error != null
    val shape = RoundedCornerShape(surface.radius)
    val interaction = remember { MutableInteractionSource() }
    val state = rememberInteractionUiState(interaction)
    var secretVisible by remember { mutableStateOf(false) }
    val resolvedTransformation = when {
        password && !secretVisible -> PasswordVisualTransformation()
        else -> visualTransformation
    }
    val resolvedLabel = if (recipe.blankLabelAsNull) label?.takeIf { it.isNotBlank() } else label
    val resolvedPlaceholder = placeholder ?: resolvedLabel.takeIf { recipe.placeholderFromLabel }
    val resolvedFocusedSurface = focusedSurface ?: recipe.focusedSurface
    val resolvedErrorBorderWidth = errorBorderWidth ?: recipe.errorBorderWidth ?: 1.dp
    val resolvedDisabledTextColor = disabledTextColor ?: recipe.disabledTextColor
    val resolvedTextStyle = textStyle ?: recipe.textStyle
    val resolvedPlaceholderStyle = placeholderStyle ?: recipe.placeholderStyle
    val useFocusedSurface = state.focused && !isError && resolvedFocusedSurface != null
    var container = modifier
        .fillMaxWidth()
        .themeSurface(
            style = if (useFocusedSurface) resolvedFocusedSurface!! else surface,
            theme = theme,
            hovered = state.hovered && !disabled,
            pressed = state.pressed && !disabled,
            focused = state.focused && !disabled && resolvedFocusedSurface == null,
        )
    if (isError) {
        container = container.border(resolvedErrorBorderWidth, theme.colors.danger, shape)
    }
    Column(
        modifier = Modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(labelGap ?: recipe.labelGap ?: theme.spacing.xs),
    ) {
        if (resolvedLabel != null) {
            val labelText = labelStyle ?: caption
            Text(
                text = resolvedLabel,
                color = when {
                    isError -> theme.colors.danger
                    state.focused -> theme.colors.focusRing
                    else -> theme.colors.textMuted
                },
                fontSize = labelText.size,
                fontWeight = FontWeight.SemiBold,
                modifier = Modifier.padding(
                    start = labelPaddingStart ?: recipe.labelPaddingStart ?: theme.spacing.xs,
                ),
            )
        }
        BasicTextField(
            value = value,
            onValueChange = onChange,
            modifier = container,
            enabled = !disabled,
            interactionSource = interaction,
            singleLine = singleLine,
            minLines = minLines,
            maxLines = maxLines,
            textStyle = TextStyle(
                color = if (disabled && resolvedDisabledTextColor != null) resolvedDisabledTextColor else theme.colors.textPrimary,
                fontSize = (resolvedTextStyle ?: body).size,
                fontWeight = (resolvedTextStyle ?: body).weight,
            ),
            cursorBrush = SolidColor(if (isError) theme.colors.danger else theme.colors.focusRing),
            visualTransformation = resolvedTransformation,
            keyboardOptions = keyboardOptions ?: KeyboardOptions(
                keyboardType = if (password) KeyboardType.Password else KeyboardType.Text,
                imeAction = if (onSubmit != null) ImeAction.Done else ImeAction.Default,
            ),
            keyboardActions = keyboardActions ?: KeyboardActions(onDone = { onSubmit?.invoke() }),
            decorationBox = { innerTextField ->
                GrooveFieldDecoration(
                    theme = theme,
                    value = value,
                    focused = state.focused,
                    placeholder = resolvedPlaceholder,
                    placeholderStyle = resolvedPlaceholderStyle ?: resolvedTextStyle ?: body,
                    icon = icon,
                    password = password,
                    secretVisible = secretVisible,
                    onToggleSecret = { secretVisible = !secretVisible },
                    trailingIcon = trailingIcon,
                    minHeight = minHeight ?: recipe.minHeight ?: 48.dp,
                    contentPaddingHorizontal = contentPaddingHorizontal
                        ?: recipe.contentPaddingHorizontal ?: theme.spacing.md,
                    contentPaddingVertical = contentPaddingVertical
                        ?: recipe.contentPaddingVertical ?: theme.spacing.sm,
                    innerTextField = innerTextField,
                )
            },
        )
        FieldErrorText(error, theme)
    }
}
