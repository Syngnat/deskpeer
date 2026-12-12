package top.syngnat.deskpeer.ui.n4.screens

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.model.FsRoot
import top.syngnat.deskpeer.ui.design.components.Field as DesignField
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant

internal sealed interface N4FileDialogState {
    data object None : N4FileDialogState
    data class NewFolder(val isRemote: Boolean) : N4FileDialogState
    data class Rename(val isRemote: Boolean, val path: String, val currentName: String) : N4FileDialogState
    data class DeleteConfirm(val isRemote: Boolean, val count: Int) : N4FileDialogState
}

@Composable
internal fun n4LocalizedRootLabel(root: FsRoot): String = when (root.id) {
    "all_disks" -> stringResource(R.string.files_root_all)
    "internal" -> stringResource(R.string.files_root_internal)
    "desktop" -> stringResource(R.string.files_root_desktop)
    "downloads" -> stringResource(R.string.files_root_downloads)
    "dcim" -> stringResource(R.string.files_root_dcim)
    "documents" -> stringResource(R.string.files_root_documents)
    "pictures" -> stringResource(R.string.files_root_pictures)
    "home" -> stringResource(R.string.files_root_home)
    "deskpeer_downloads" -> stringResource(R.string.files_root_deskpeer)
    else -> root.label.ifBlank { root.path }
}

@Composable
internal fun N4FileManagerDialogHost(
    dialog: N4FileDialogState,
    onDismiss: () -> Unit,
    onCreateFolder: (isRemote: Boolean, name: String) -> Unit,
    onRename: (isRemote: Boolean, path: String, newName: String) -> Unit,
    onConfirmDelete: (isRemote: Boolean) -> Unit,
) {
    val n4 = LocalN4Palette.current
    val shape = RoundedCornerShape(N4TokensGen.RadiusLg)
    when (dialog) {
        N4FileDialogState.None -> Unit
        is N4FileDialogState.NewFolder -> {
            var name by remember(dialog) { mutableStateOf("") }
            AlertDialog(
                onDismissRequest = onDismiss,
                shape = shape,
                containerColor = n4.heroStart,
                title = {
                    Text(
                        text = stringResource(R.string.files_dialog_new_folder_title),
                        color = n4.textPrimary,
                        fontSize = N4TokensGen.TextMd,
                        fontWeight = FontWeight.SemiBold,
                    )
                },
                text = {
                    DesignField(
                        value = name,
                        onChange = { name = it },
                        label = stringResource(R.string.files_dialog_folder_name_label),
                        placeholder = stringResource(R.string.files_dialog_folder_name_label),
                    )
                },
                confirmButton = {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
                    ) {
                        DesignButton(
                            label = stringResource(R.string.files_dialog_cancel),
                            onClick = onDismiss,
                            modifier = Modifier.weight(1f),
                            variant = DesignButtonVariant.Secondary,
                        )
                        DesignButton(
                            label = stringResource(R.string.files_dialog_create),
                            onClick = {
                                onCreateFolder(dialog.isRemote, name.trim())
                                onDismiss()
                            },
                            modifier = Modifier.weight(1f),
                            disabled = !(name.trim().isNotEmpty()),
                            variant = DesignButtonVariant.Primary,
                        )
                    }
                },
            )
        }
        is N4FileDialogState.Rename -> {
            var name by remember(dialog) { mutableStateOf(dialog.currentName) }
            AlertDialog(
                onDismissRequest = onDismiss,
                shape = shape,
                containerColor = n4.heroStart,
                title = {
                    Text(
                        text = stringResource(R.string.files_dialog_rename_title),
                        color = n4.textPrimary,
                        fontSize = N4TokensGen.TextMd,
                        fontWeight = FontWeight.SemiBold,
                    )
                },
                text = {
                    DesignField(
                        value = name,
                        onChange = { name = it },
                        label = stringResource(R.string.files_dialog_new_name_label),
                        placeholder = dialog.currentName,
                    )
                },
                confirmButton = {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
                    ) {
                        DesignButton(
                            label = stringResource(R.string.files_dialog_cancel),
                            onClick = onDismiss,
                            modifier = Modifier.weight(1f),
                            variant = DesignButtonVariant.Secondary,
                        )
                        DesignButton(
                            label = stringResource(R.string.files_dialog_confirm),
                            onClick = {
                                onRename(dialog.isRemote, dialog.path, name.trim())
                                onDismiss()
                            },
                            modifier = Modifier.weight(1f),
                            disabled = !(name.trim().isNotEmpty() && name.trim() != dialog.currentName),
                            variant = DesignButtonVariant.Primary,
                        )
                    }
                },
            )
        }
        is N4FileDialogState.DeleteConfirm -> {
            AlertDialog(
                onDismissRequest = onDismiss,
                shape = shape,
                containerColor = n4.heroStart,
                title = {
                    Text(
                        text = stringResource(R.string.files_dialog_delete_title),
                        color = n4.textPrimary,
                        fontSize = N4TokensGen.TextMd,
                        fontWeight = FontWeight.SemiBold,
                    )
                },
                text = {
                    Column(verticalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2)) {
                        Text(
                            text = stringResource(R.string.files_dialog_delete_body, dialog.count),
                            color = n4.textSecondary,
                            fontSize = N4TokensGen.TextBase,
                        )
                    }
                },
                confirmButton = {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(N4TokensGen.SpaceS2),
                    ) {
                        DesignButton(
                            label = stringResource(R.string.files_dialog_cancel),
                            onClick = onDismiss,
                            modifier = Modifier.weight(1f),
                            variant = DesignButtonVariant.Secondary,
                        )
                        DesignButton(
                            label = stringResource(R.string.files_dialog_delete_confirm),
                            onClick = {
                                onConfirmDelete(dialog.isRemote)
                                onDismiss()
                            },
                            modifier = Modifier.weight(1f),
                            variant = DesignButtonVariant.Danger,
                        )
                    }
                },
            )
        }
    }
}
