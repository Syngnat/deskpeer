package top.syngnat.deskpeer.ui.components

import android.net.Uri
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.platform.LocalContext
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import top.syngnat.deskpeer.core.session.AndroidLocalFsProvider
import top.syngnat.deskpeer.core.session.FileManagerController
import top.syngnat.deskpeer.core.session.MediaPickerSupport

internal data class FileUploadPickers(
    val pickSystemFiles: () -> Unit,
    val pickMedia: () -> Unit,
)

@Composable
internal fun rememberFileUploadPickers(controller: FileManagerController): FileUploadPickers {
    val context = LocalContext.current
    val coroutineScope = rememberCoroutineScope()
    val mediaPickLimit = remember { MediaPickerSupport.resolvePlatformMediaPickLimit() }

    val enqueueUris: (List<Uri>) -> Unit = { uris ->
        if (uris.isNotEmpty()) {
            val appCtx = context.applicationContext
            coroutineScope.launch {
                val sources = withContext(Dispatchers.IO) {
                    AndroidLocalFsProvider.resolveExternalSources(appCtx, uris)
                }
                if (sources.isNotEmpty()) {
                    controller.uploadExternalFiles(sources)
                }
            }
        }
    }

    val pickFilesLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.OpenMultipleDocuments(),
        onResult = enqueueUris,
    )
    val pickMediaLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.PickMultipleVisualMedia(mediaPickLimit),
        onResult = enqueueUris,
    )

    return FileUploadPickers(
        pickSystemFiles = { pickFilesLauncher.launch(arrayOf("*/*")) },
        pickMedia = {
            pickMediaLauncher.launch(
                PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageAndVideo),
            )
        },
    )
}
