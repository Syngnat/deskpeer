package top.syngnat.deskpeer.ui.n4.screens

import android.Manifest
import android.app.Activity
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Bundle
import android.speech.RecognitionListener
import android.speech.RecognizerIntent
import android.speech.SpeechRecognizer
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Mic
import androidx.compose.material.icons.outlined.Stop
import androidx.compose.material3.Icon
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.ui.n4.styles.LocalN4Palette
import top.syngnat.deskpeer.ui.n4.styles.N4TokensGen
import java.util.Locale

@Composable
internal fun N4AgentVoiceInputButton(
    enabled: Boolean,
    onTranscribed: (String) -> Unit,
    onUnavailable: (String) -> Unit,
) {
    val n4 = LocalN4Palette.current
    val context = LocalContext.current
    val voiceDesc = stringResource(R.string.agent_voice_hold_desc)
    val listeningDesc = stringResource(R.string.agent_voice_listening)
    val unavailableMsg = stringResource(R.string.agent_voice_unavailable)
    val micPermissionMsg = stringResource(R.string.agent_voice_permission_denied)

    var listening by remember { mutableStateOf(false) }
    var activeRecognizer by remember { mutableStateOf<SpeechRecognizer?>(null) }

    fun stopInProcessRecognizer() {
        val rec = activeRecognizer
        activeRecognizer = null
        listening = false
        runCatching {
            rec?.stopListening()
            rec?.cancel()
            rec?.destroy()
        }
    }

    DisposableEffect(Unit) {
        onDispose { stopInProcessRecognizer() }
    }

    fun buildSpeechIntent(partial: Boolean): Intent = Intent(RecognizerIntent.ACTION_RECOGNIZE_SPEECH).apply {
        putExtra(RecognizerIntent.EXTRA_LANGUAGE_MODEL, RecognizerIntent.LANGUAGE_MODEL_FREE_FORM)
        putExtra(RecognizerIntent.EXTRA_LANGUAGE, Locale.getDefault().toLanguageTag())
        putExtra(RecognizerIntent.EXTRA_PARTIAL_RESULTS, partial)
        putExtra(RecognizerIntent.EXTRA_PROMPT, voiceDesc)
    }

    fun startInProcessRecognizer() {
        stopInProcessRecognizer()
        if (!SpeechRecognizer.isRecognitionAvailable(context)) {
            onUnavailable(unavailableMsg)
            return
        }
        val recognizer = runCatching { SpeechRecognizer.createSpeechRecognizer(context) }.getOrNull()
        if (recognizer == null) {
            onUnavailable(unavailableMsg)
            return
        }
        activeRecognizer = recognizer
        listening = true
        recognizer.setRecognitionListener(
            object : RecognitionListener {
                override fun onReadyForSpeech(params: Bundle?) = Unit
                override fun onBeginningOfSpeech() = Unit
                override fun onRmsChanged(rmsdB: Float) = Unit
                override fun onBufferReceived(buffer: ByteArray?) = Unit
                override fun onEndOfSpeech() {
                    listening = false
                }

                override fun onError(error: Int) {
                    val silent = error == SpeechRecognizer.ERROR_NO_MATCH ||
                        error == SpeechRecognizer.ERROR_SPEECH_TIMEOUT ||
                        error == SpeechRecognizer.ERROR_CLIENT
                    stopInProcessRecognizer()
                    if (!silent) {
                        onUnavailable(unavailableMsg)
                    }
                }

                override fun onResults(results: Bundle?) {
                    val text = results?.getStringArrayList(SpeechRecognizer.RESULTS_RECOGNITION)
                        ?.firstOrNull()?.trim().orEmpty()
                    stopInProcessRecognizer()
                    if (text.isNotEmpty()) {
                        onTranscribed(text)
                    }
                }

                override fun onPartialResults(partialResults: Bundle?) = Unit
                override fun onEvent(eventType: Int, params: Bundle?) = Unit
            },
        )
        runCatching {
            recognizer.startListening(buildSpeechIntent(partial = true))
        }.onFailure {
            stopInProcessRecognizer()
            onUnavailable(unavailableMsg)
        }
    }

    val audioPermLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.RequestPermission(),
    ) { granted ->
        if (granted) {
            startInProcessRecognizer()
        } else {
            onUnavailable(micPermissionMsg)
        }
    }

    val activityLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.StartActivityForResult(),
    ) { result ->
        if (result.resultCode == Activity.RESULT_OK) {
            val matches = result.data?.getStringArrayListExtra(RecognizerIntent.EXTRA_RESULTS)
            val text = matches?.firstOrNull()?.trim().orEmpty()
            if (text.isNotEmpty()) {
                onTranscribed(text)
            }
        }
    }

    fun triggerVoiceInput() {
        if (listening) {
            stopInProcessRecognizer()
            return
        }
        val activityIntent = buildSpeechIntent(partial = false)
        val hasActivity = runCatching {
            activityIntent.resolveActivity(context.packageManager) != null
        }.getOrDefault(false)
        if (hasActivity) {
            val launched = runCatching { activityLauncher.launch(activityIntent) }.isSuccess
            if (launched) return
        }
        if (SpeechRecognizer.isRecognitionAvailable(context)) {
            val hasMicPerm = ContextCompat.checkSelfPermission(
                context,
                Manifest.permission.RECORD_AUDIO,
            ) == PackageManager.PERMISSION_GRANTED
            if (hasMicPerm) {
                startInProcessRecognizer()
            } else {
                audioPermLauncher.launch(Manifest.permission.RECORD_AUDIO)
            }
            return
        }
        // Final fallback: attempt direct launch in case OEM package visibility still resolves it.
        runCatching { activityLauncher.launch(activityIntent) }.onFailure {
            onUnavailable(unavailableMsg)
        }
    }

    val shape = RoundedCornerShape(N4TokensGen.RadiusSm)
    val tintColor = when {
        listening -> n4.stageDanger
        enabled -> n4.stageMuted
        else -> n4.stageMuted.copy(alpha = 0.45f)
    }
    Box(
        modifier = Modifier
            .size(36.dp)
            .clip(shape)
            .then(
                if (listening) {
                    Modifier
                        .background(n4.stageDanger.copy(alpha = 0.2f), shape)
                        .border(1.dp, n4.stageDanger, shape)
                } else {
                    Modifier
                },
            )
            .clickable(enabled = enabled || listening, role = Role.Button) { triggerVoiceInput() }
            .semantics { contentDescription = if (listening) listeningDesc else voiceDesc },
        contentAlignment = Alignment.Center,
    ) {
        Icon(
            imageVector = if (listening) Icons.Outlined.Stop else Icons.Outlined.Mic,
            contentDescription = null,
            tint = tintColor,
            modifier = Modifier.size(19.dp),
        )
    }
}
