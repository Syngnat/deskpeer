package top.syngnat.deskpeer.ui.components

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.provider.Settings
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.camera.core.Camera
import androidx.camera.core.CameraSelector
import androidx.camera.core.ImageAnalysis
import androidx.camera.core.ImageProxy
import androidx.camera.core.Preview
import androidx.camera.lifecycle.ProcessCameraProvider
import androidx.camera.view.PreviewView
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.CameraAlt
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.FlashOff
import androidx.compose.material.icons.outlined.FlashOn
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.core.content.ContextCompat
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.google.zxing.BarcodeFormat
import com.google.zxing.BinaryBitmap
import com.google.zxing.DecodeHintType
import com.google.zxing.MultiFormatReader
import com.google.zxing.PlanarYUVLuminanceSource
import com.google.zxing.common.HybridBinarizer
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.net.ApiClient
import top.syngnat.deskpeer.ui.theme.LocalDeskPeerPalette
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean
import top.syngnat.deskpeer.ui.design.components.Button as DesignButton
import top.syngnat.deskpeer.ui.design.components.ButtonVariant as DesignButtonVariant

@Composable
fun QrScannerDialog(
    onScanned: (String) -> Unit,
    onDismiss: () -> Unit,
) {
    val context = LocalContext.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val p = LocalDeskPeerPalette.current
    val cameraErrorFallback = stringResource(R.string.qr_scanner_camera_error)

    var hasCameraPermission by remember {
        mutableStateOf(
            ContextCompat.checkSelfPermission(context, Manifest.permission.CAMERA) ==
                PackageManager.PERMISSION_GRANTED,
        )
    }
    var permissionRequested by remember { mutableStateOf(false) }
    var torchEnabled by remember { mutableStateOf(false) }
    var hasFlash by remember { mutableStateOf(false) }
    var invalidCodeHint by remember { mutableStateOf(false) }
    var cameraError by remember { mutableStateOf<String?>(null) }
    var boundCamera by remember { mutableStateOf<Camera?>(null) }
    val scannedOnce = remember { AtomicBoolean(false) }
    val mainExecutor = remember(context) { ContextCompat.getMainExecutor(context) }

    val permissionLauncher = rememberLauncherForActivityResult(
        ActivityResultContracts.RequestPermission(),
    ) { granted ->
        permissionRequested = true
        hasCameraPermission = granted
    }

    LaunchedEffect(Unit) {
        if (!hasCameraPermission && !permissionRequested) {
            permissionRequested = true
            permissionLauncher.launch(Manifest.permission.CAMERA)
        }
    }

    Dialog(
        onDismissRequest = onDismiss,
        properties = DialogProperties(
            usePlatformDefaultWidth = false,
            dismissOnClickOutside = false,
        ),
    ) {
        Box(
            modifier = Modifier
                .fillMaxSize()
                .background(Color(0xFF0B090E)),
        ) {
            if (hasCameraPermission) {
                val previewView = remember(context) {
                    PreviewView(context).apply {
                        implementationMode = PreviewView.ImplementationMode.COMPATIBLE
                    }
                }
                val analyzerExecutor = remember { Executors.newSingleThreadExecutor() }

                DisposableEffect(lifecycleOwner, previewView) {
                    val cameraProviderFuture = ProcessCameraProvider.getInstance(context)
                    var cameraProvider: ProcessCameraProvider? = null
                    val reader = MultiFormatReader().apply {
                        setHints(
                            mapOf(
                                DecodeHintType.POSSIBLE_FORMATS to listOf(BarcodeFormat.QR_CODE),
                                DecodeHintType.TRY_HARDER to true,
                            ),
                        )
                    }

                    val listener = Runnable {
                        runCatching {
                            val provider = cameraProviderFuture.get()
                            cameraProvider = provider
                            val preview = Preview.Builder().build().also {
                                it.surfaceProvider = previewView.surfaceProvider
                            }
                            val analysis = ImageAnalysis.Builder()
                                .setBackpressureStrategy(ImageAnalysis.STRATEGY_KEEP_ONLY_LATEST)
                                .build()
                                .also { imageAnalysis ->
                                    imageAnalysis.setAnalyzer(analyzerExecutor) { image ->
                                        try {
                                            if (scannedOnce.get()) return@setAnalyzer
                                            val decoded = decodeQrFromImage(reader, image)
                                            if (!decoded.isNullOrBlank()) {
                                                if (ApiClient.extractQrSessionId(decoded) != null) {
                                                    if (scannedOnce.compareAndSet(false, true)) {
                                                        mainExecutor.execute { onScanned(decoded) }
                                                    }
                                                } else {
                                                    mainExecutor.execute { invalidCodeHint = true }
                                                }
                                            }
                                        } finally {
                                            image.close()
                                        }
                                    }
                                }

                            provider.unbindAll()
                            val camera = provider.bindToLifecycle(
                                lifecycleOwner,
                                CameraSelector.DEFAULT_BACK_CAMERA,
                                preview,
                                analysis,
                            )
                            boundCamera = camera
                            hasFlash = camera.cameraInfo.hasFlashUnit()
                        }.onFailure { err ->
                            cameraError = err.message ?: cameraErrorFallback
                        }
                    }

                    cameraProviderFuture.addListener(listener, mainExecutor)

                    onDispose {
                        runCatching { boundCamera?.cameraControl?.enableTorch(false) }
                        runCatching { cameraProvider?.unbindAll() }
                        analyzerExecutor.shutdown()
                    }
                }

                AndroidView(
                    factory = { previewView },
                    modifier = Modifier.fillMaxSize(),
                )

                // Viewfinder mask + 12T rose-gold reticle
                Canvas(modifier = Modifier.fillMaxSize()) {
                    val boxSize = (minOf(size.width, size.height) * 0.64f).coerceIn(200f, 760f)
                    val left = (size.width - boxSize) / 2f
                    val top = (size.height - boxSize) / 2f
                    drawRect(color = Color.Black.copy(alpha = 0.45f))
                    drawRoundRect(
                        color = p.accent,
                        topLeft = Offset(left, top),
                        size = Size(boxSize, boxSize),
                        cornerRadius = CornerRadius(24f, 24f),
                        style = Stroke(width = 4f),
                    )
                }

                // Bottom scan guidance & error feedback
                Column(
                    modifier = Modifier
                        .align(Alignment.BottomCenter)
                        .fillMaxWidth()
                        .padding(horizontal = 24.dp, vertical = 40.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    if (cameraError != null) {
                        Text(
                            text = cameraError.orEmpty(),
                            color = p.danger,
                            style = MaterialTheme.typography.bodyMedium,
                            textAlign = TextAlign.Center,
                        )
                        Spacer(Modifier.height(10.dp))
                    } else if (invalidCodeHint) {
                        Text(
                            text = stringResource(R.string.qr_scanner_invalid_code),
                            color = p.accent,
                            style = MaterialTheme.typography.bodyMedium,
                            textAlign = TextAlign.Center,
                            modifier = Modifier
                                .clip(RoundedCornerShape(12.dp))
                                .background(Color.Black.copy(alpha = 0.65f))
                                .padding(horizontal = 14.dp, vertical = 8.dp),
                        )
                        Spacer(Modifier.height(10.dp))
                    }
                    Text(
                        text = stringResource(R.string.qr_scanner_hint),
                        color = Color.White,
                        style = MaterialTheme.typography.bodyMedium,
                        textAlign = TextAlign.Center,
                        modifier = Modifier
                            .clip(RoundedCornerShape(12.dp))
                            .background(Color.Black.copy(alpha = 0.55f))
                            .padding(horizontal = 16.dp, vertical = 10.dp),
                    )
                }
            } else {
                // Permission denied or awaiting permission card
                Column(
                    modifier = Modifier
                        .align(Alignment.Center)
                        .padding(24.dp)
                        .clip(RoundedCornerShape(20.dp))
                        .background(p.surface)
                        .border(1.dp, p.border, RoundedCornerShape(20.dp))
                        .padding(24.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    Box(
                        modifier = Modifier
                            .size(56.dp)
                            .clip(CircleShape)
                            .background(p.accentSoft),
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(
                            Icons.Outlined.CameraAlt,
                            contentDescription = null,
                            tint = p.accent,
                            modifier = Modifier.size(28.dp),
                        )
                    }
                    Spacer(Modifier.height(14.dp))
                    Text(
                        text = stringResource(R.string.qr_scanner_permission_title),
                        color = p.textPrimary,
                        style = MaterialTheme.typography.titleMedium,
                        textAlign = TextAlign.Center,
                    )
                    Spacer(Modifier.height(8.dp))
                    Text(
                        text = stringResource(R.string.qr_scanner_permission_body),
                        color = p.textMuted,
                        style = MaterialTheme.typography.bodyMedium,
                        textAlign = TextAlign.Center,
                    )
                    Spacer(Modifier.height(18.dp))
                    DesignButton(
                        label = stringResource(R.string.qr_scanner_permission_retry),
                        onClick = { permissionLauncher.launch(Manifest.permission.CAMERA) },
                    )
                    Spacer(Modifier.height(10.dp))
                    DesignButton(variant = DesignButtonVariant.Secondary,
                        label = stringResource(R.string.qr_scanner_open_settings),
                        onClick = {
                            val intent = Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS).apply {
                                data = Uri.fromParts("package", context.packageName, null)
                                addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                            }
                            runCatching { context.startActivity(intent) }
                        },
                    )
                    Spacer(Modifier.height(10.dp))
                    DesignButton(variant = DesignButtonVariant.Secondary,
                        label = stringResource(R.string.qr_scanner_manual_fallback),
                        onClick = onDismiss,
                    )
                }
            }

            // Top bar with title, flashlight toggle, and explicit close button
            Row(
                modifier = Modifier
                    .align(Alignment.TopCenter)
                    .fillMaxWidth()
                    .statusBarsPadding()
                    .padding(horizontal = 12.dp, vertical = 12.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                IconButton(
                    onClick = onDismiss,
                    modifier = Modifier
                        .clip(CircleShape)
                        .background(Color.Black.copy(alpha = 0.52f)),
                ) {
                    Icon(
                        Icons.Outlined.Close,
                        contentDescription = stringResource(R.string.qr_scanner_close),
                        tint = Color.White,
                    )
                }
                Text(
                    text = stringResource(R.string.qr_scanner_title),
                    color = Color.White,
                    style = MaterialTheme.typography.titleMedium,
                )
                if (hasCameraPermission && hasFlash) {
                    IconButton(
                        onClick = {
                            val next = !torchEnabled
                            torchEnabled = next
                            boundCamera?.cameraControl?.enableTorch(next)
                        },
                        modifier = Modifier
                            .clip(CircleShape)
                            .background(Color.Black.copy(alpha = 0.52f)),
                    ) {
                        Icon(
                            if (torchEnabled) Icons.Outlined.FlashOn else Icons.Outlined.FlashOff,
                            contentDescription = stringResource(R.string.qr_scanner_torch),
                            tint = if (torchEnabled) p.accent else Color.White,
                        )
                    }
                } else {
                    Spacer(Modifier.size(48.dp))
                }
            }
        }
    }
}

private fun decodeQrFromImage(reader: MultiFormatReader, image: ImageProxy): String? {
    val plane = image.planes.firstOrNull() ?: return null
    val width = image.width
    val height = image.height
    if (width <= 0 || height <= 0) return null
    val buffer = plane.buffer
    val rowStride = plane.rowStride
    val pixelStride = plane.pixelStride
    val data = ByteArray(width * height)
    if (pixelStride == 1 && rowStride == width) {
        buffer.rewind()
        buffer.get(data, 0, data.size)
    } else {
        val rowBuffer = ByteArray(rowStride)
        for (row in 0 until height) {
            val rowPos = row * rowStride
            if (rowPos >= buffer.limit()) break
            buffer.position(rowPos)
            val remaining = minOf(rowStride, buffer.remaining())
            buffer.get(rowBuffer, 0, remaining)
            val destOffset = row * width
            if (pixelStride == 1) {
                System.arraycopy(rowBuffer, 0, data, destOffset, minOf(width, remaining))
            } else {
                var col = 0
                var srcIdx = 0
                while (col < width && srcIdx < remaining) {
                    data[destOffset + col] = rowBuffer[srcIdx]
                    col++
                    srcIdx += pixelStride
                }
            }
        }
    }

    val source = PlanarYUVLuminanceSource(data, width, height, 0, 0, width, height, false)
    val candidates = listOf(
        BinaryBitmap(HybridBinarizer(source)),
        BinaryBitmap(HybridBinarizer(source.invert())),
    )
    for (bitmap in candidates) {
        val result = runCatching {
            reader.decodeWithState(bitmap)
        }.getOrNull()
        reader.reset()
        if (result != null && result.text.isNotBlank()) {
            return result.text
        }
    }
    return null
}
