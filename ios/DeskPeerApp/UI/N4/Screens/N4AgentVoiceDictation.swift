import Foundation
import SwiftUI

#if canImport(Speech) && canImport(AVFoundation)
import AVFoundation
import Speech

@MainActor
final class N4AgentVoiceDictationController: ObservableObject {
    @Published var isRecording: Bool = false
    @Published var errorMessage: String? = nil

    private var activeRecognizer: SFSpeechRecognizer? = nil
    private var recognitionRequest: SFSpeechAudioBufferRecognitionRequest?
    private var recognitionTask: SFSpeechRecognitionTask?
    private let audioEngine = AVAudioEngine()
    private var prefixText: String = ""

    var isAvailable: Bool {
        resolveRecognizer() != nil
    }

    func toggle(currentText: String, onTextUpdate: @escaping (String) -> Void) {
        if isRecording {
            stop()
            return
        }
        start(currentText: currentText, onTextUpdate: onTextUpdate)
    }

    func stop() {
        if audioEngine.isRunning {
            audioEngine.stop()
            audioEngine.inputNode.removeTap(onBus: 0)
        }
        recognitionRequest?.endAudio()
        recognitionTask?.cancel()
        recognitionRequest = nil
        recognitionTask = nil
        activeRecognizer = nil
        isRecording = false
    }

    private func resolveRecognizer() -> SFSpeechRecognizer? {
        var candidates: [Locale] = [Locale.current]
        if let preferred = Locale.preferredLanguages.first {
            candidates.append(Locale(identifier: preferred))
        }
        candidates.append(Locale(identifier: "zh-CN"))
        candidates.append(Locale(identifier: "en-US"))
        var fallback: SFSpeechRecognizer?
        for locale in candidates {
            guard let rec = SFSpeechRecognizer(locale: locale) else { continue }
            if rec.isAvailable {
                return rec
            }
            if fallback == nil {
                fallback = rec
            }
        }
        return fallback
    }

    private func start(currentText: String, onTextUpdate: @escaping (String) -> Void) {
        errorMessage = nil
        SFSpeechRecognizer.requestAuthorization { [weak self] authStatus in
            Task { @MainActor [weak self] in
                guard let self else { return }
                guard authStatus == .authorized else {
                    self.errorMessage = L10n.t("请在系统设置中允许语音识别权限。")
                    return
                }
                AVAudioSession.sharedInstance().requestRecordPermission { [weak self] micGranted in
                    Task { @MainActor [weak self] in
                        guard let self else { return }
                        guard micGranted else {
                            self.errorMessage = L10n.t("请在系统设置中允许麦克风权限。")
                            return
                        }
                        self.beginAudioSession(currentText: currentText, onTextUpdate: onTextUpdate)
                    }
                }
            }
        }
    }

    private func beginAudioSession(currentText: String, onTextUpdate: @escaping (String) -> Void) {
        stop()
        guard let recognizer = resolveRecognizer(), recognizer.isAvailable else {
            errorMessage = L10n.t("当前设备语音识别暂不可用，可直接点击键盘麦克风键输入。")
            return
        }
        activeRecognizer = recognizer
        do {
            let audioSession = AVAudioSession.sharedInstance()
            try audioSession.setCategory(.record, mode: .measurement, options: .duckOthers)
            try audioSession.setActive(true, options: .notifyOthersOnDeactivation)

            let req = SFSpeechAudioBufferRecognitionRequest()
            req.shouldReportPartialResults = true
            self.recognitionRequest = req
            self.prefixText = currentText.trimmingCharacters(in: .whitespacesAndNewlines)

            let inputNode = audioEngine.inputNode
            let recordingFormat = inputNode.outputFormat(forBus: 0)
            guard recordingFormat.sampleRate > 0, recordingFormat.channelCount > 0 else {
                errorMessage = L10n.t("无法初始化麦克风音频输入，请重试。")
                stop()
                return
            }
            inputNode.removeTap(onBus: 0)
            inputNode.installTap(onBus: 0, bufferSize: 1024, format: recordingFormat) { buffer, _ in
                req.append(buffer)
            }
            audioEngine.prepare()
            try audioEngine.start()
            isRecording = true

            recognitionTask = recognizer.recognitionTask(with: req) { [weak self] result, err in
                Task { @MainActor [weak self] in
                    guard let self else { return }
                    if let result {
                        let spoken = result.bestTranscription.formattedString
                        if self.prefixText.isEmpty {
                            onTextUpdate(spoken)
                        } else if !spoken.isEmpty {
                            onTextUpdate("\(self.prefixText) \(spoken)")
                        }
                        if result.isFinal {
                            self.stop()
                        }
                    } else if let err {
                        if self.isRecording {
                            self.errorMessage = err.localizedDescription
                        }
                        self.stop()
                    }
                }
            }
        } catch {
            errorMessage = error.localizedDescription
            stop()
        }
    }
}
#else
@MainActor
final class N4AgentVoiceDictationController: ObservableObject {
    @Published var isRecording: Bool = false
    @Published var errorMessage: String? = nil

    var isAvailable: Bool { false }

    func toggle(currentText: String, onTextUpdate: @escaping (String) -> Void) {
        errorMessage = L10n.t("当前设备语音识别暂不可用，可直接点击键盘麦克风键输入。")
    }

    func stop() {
        isRecording = false
    }
}
#endif
