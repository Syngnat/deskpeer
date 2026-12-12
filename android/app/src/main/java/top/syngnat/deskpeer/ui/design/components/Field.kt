package top.syngnat.deskpeer.ui.design.components

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Visibility
import androidx.compose.material.icons.outlined.VisibilityOff
import androidx.compose.material3.Icon
import androidx.compose.material3.LocalTextStyle
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import top.syngnat.deskpeer.ui.design.LocalThemeStyle
import top.syngnat.deskpeer.ui.design.SurfaceStyle
import top.syngnat.deskpeer.ui.design.TextStyleRole as DesignTextStyle
import top.syngnat.deskpeer.ui.design.ThemeStyle

/**
 * Themed text field. The default groove layout renders the label above the
 * field; [outlined] switches to the Material outlined chrome (label inside the
 * border) for presets whose recipe opts in, while the recipe still supplies
 * the corner radius.
 */
@Composable
fun Field(
    value: String,
    onChange: (String) -> Unit,
    theme: ThemeStyle = LocalThemeStyle.current,
    modifier: Modifier = Modifier,
    label: String? = null,
    placeholder: String? = null,
    icon: ImageVector? = null,
    password: Boolean = false,
    error: String? = null,
    hasError: Boolean = false,
    disabled: Boolean = false,
    onSubmit: (() -> Unit)? = null,
    minHeight: Dp? = null,
    singleLine: Boolean = true,
    minLines: Int = 1,
    maxLines: Int = if (singleLine) 1 else Int.MAX_VALUE,
    visualTransformation: VisualTransformation = VisualTransformation.None,
    keyboardOptions: KeyboardOptions? = null,
    keyboardActions: KeyboardActions? = null,
    trailingIcon: (@Composable () -> Unit)? = null,
    textStyle: DesignTextStyle? = null,
    placeholderStyle: DesignTextStyle? = null,
    labelStyle: DesignTextStyle? = null,
    labelGap: Dp? = null,
    labelPaddingStart: Dp? = null,
    contentPaddingHorizontal: Dp? = null,
    contentPaddingVertical: Dp? = null,
    errorBorderWidth: Dp? = null,
    disabledTextColor: androidx.compose.ui.graphics.Color? = null,
    focusedSurface: SurfaceStyle? = null,
    outlined: Boolean? = null,
) {
    if (outlined ?: theme.components.field.outlined) {
        OutlinedField(
            value = value,
            onChange = onChange,
            theme = theme,
            modifier = modifier,
            label = label,
            password = password,
            error = error,
            hasError = hasError,
            disabled = disabled,
            minLines = minLines,
            maxLines = maxLines,
            visualTransformation = visualTransformation,
            keyboardOptions = keyboardOptions,
            keyboardActions = keyboardActions,
            trailingIcon = trailingIcon,
            radius = theme.components.field.outlinedRadius,
        )
        return
    }
    GrooveField(
        value = value,
        onChange = onChange,
        theme = theme,
        modifier = modifier,
        label = label,
        placeholder = placeholder,
        icon = icon,
        password = password,
        error = error,
        hasError = hasError,
        disabled = disabled,
        onSubmit = onSubmit,
        minHeight = minHeight,
        singleLine = singleLine,
        minLines = minLines,
        maxLines = maxLines,
        visualTransformation = visualTransformation,
        keyboardOptions = keyboardOptions,
        keyboardActions = keyboardActions,
        trailingIcon = trailingIcon,
        textStyle = textStyle,
        placeholderStyle = placeholderStyle,
        labelStyle = labelStyle,
        labelGap = labelGap,
        labelPaddingStart = labelPaddingStart,
        contentPaddingHorizontal = contentPaddingHorizontal,
        contentPaddingVertical = contentPaddingVertical,
        errorBorderWidth = errorBorderWidth,
        disabledTextColor = disabledTextColor,
        focusedSurface = focusedSurface,
    )
}

@Composable
private fun OutlinedField(
    value: String,
    onChange: (String) -> Unit,
    theme: ThemeStyle,
    modifier: Modifier,
    label: String?,
    password: Boolean,
    error: String?,
    hasError: Boolean,
    disabled: Boolean,
    minLines: Int,
    maxLines: Int,
    visualTransformation: VisualTransformation,
    keyboardOptions: KeyboardOptions?,
    keyboardActions: KeyboardActions?,
    trailingIcon: (@Composable () -> Unit)?,
    radius: Dp?,
) {
    val colors = theme.colors
    var secretVisible by remember { mutableStateOf(false) }
    val resolvedTransformation = when {
        password && !secretVisible -> PasswordVisualTransformation()
        else -> visualTransformation
    }
    val resolvedTrailing: (@Composable () -> Unit)? = trailingIcon ?: if (password) {
        {
            Icon(
                imageVector = if (secretVisible) Icons.Outlined.VisibilityOff else Icons.Outlined.Visibility,
                contentDescription = null,
                tint = colors.textMuted,
                modifier = Modifier
                    .size(24.dp)
                    .clickable(role = Role.Button) { secretVisible = !secretVisible },
            )
        }
    } else {
        null
    }
    OutlinedTextField(
        value = value,
        onValueChange = onChange,
        modifier = modifier.fillMaxWidth(),
        enabled = !disabled,
        isError = hasError || error != null,
        label = if (label != null) {
            { Text(label) }
        } else {
            null
        },
        singleLine = maxLines == 1,
        minLines = minLines,
        maxLines = maxLines,
        keyboardOptions = keyboardOptions ?: KeyboardOptions.Default,
        keyboardActions = keyboardActions ?: KeyboardActions.Default,
        visualTransformation = resolvedTransformation,
        trailingIcon = resolvedTrailing,
        textStyle = LocalTextStyle.current.copy(color = colors.textPrimary),
        shape = RoundedCornerShape(radius ?: theme.radii.md),
        colors = OutlinedTextFieldDefaults.colors(
            focusedContainerColor = colors.surfaceAlt,
            unfocusedContainerColor = colors.surfaceAlt,
            disabledContainerColor = colors.surface,
            errorContainerColor = colors.surfaceAlt,
            focusedBorderColor = colors.accent,
            unfocusedBorderColor = colors.controlBorder,
            disabledBorderColor = colors.border,
            errorBorderColor = colors.danger,
            focusedLabelColor = colors.accent,
            unfocusedLabelColor = colors.textSecondary,
            cursorColor = colors.accent,
            focusedTextColor = colors.textPrimary,
            unfocusedTextColor = colors.textPrimary,
            disabledTextColor = colors.textMuted,
        ),
    )
    FieldErrorText(error, theme)
}
