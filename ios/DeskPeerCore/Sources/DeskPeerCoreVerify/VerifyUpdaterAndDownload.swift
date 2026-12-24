import CryptoKit
import Darwin
import DeskPeerCore
import Foundation

final class HardeningStubURLProtocol: URLProtocol, @unchecked Sendable {
    nonisolated(unsafe) static var handler: (@Sendable (URLRequest, HardeningStubURLProtocol, URLProtocolClient) -> Void)?
    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }
    override func startLoading() {
        guard let client, let h = Self.handler else { return }
        h(request, self, client)
    }
    override func stopLoading() {}
}

final class HeaderBox: @unchecked Sendable {
    let lock = NSLock()
    var ifRanges: [String] = []
    var encodings: [String] = []
    var count = 0
}

extension DeskPeerCoreVerify {
    static let updateSampleBytes = Data((0..<4096).map { UInt8(($0 * 17 + 5) & 0xff) })
    static let updateSampleSha = SHA256.hash(data: updateSampleBytes).map { String(format: "%02x", $0) }.joined()
    static let updateLastModHeader = "Wed, 02 Dec 2026 10:00:00 GMT"
    static let updateNilShaRelease = AppReleaseInfo(version: "0.0.53", tag: "v0.0.53", ipaName: "a.ipa", ipaUrl: URL(string: "https://example.com/a.ipa")!, size: 10, sha256: nil)

    static func makeHardeningChecker() -> AppUpdateChecker {
        let hardConfig = URLSessionConfiguration.ephemeral
        hardConfig.protocolClasses = [HardeningStubURLProtocol.self]
        let hardSession = URLSession(configuration: hardConfig)
        return AppUpdateChecker(repo: "Syngnat/deskpeer", urlSession: hardSession)
    }

    static func verifyUpdateCheckerAndResumable() async throws {
        // 7. AppUpdateChecker version comparison, markdown cleanup, and release selection
        expect(AppUpdateChecker.compareVersions("0.0.44", "0.0.43") == 1, "compareVersions 0.0.44 > 0.0.43")
        expect(AppUpdateChecker.compareVersions("0.0.43", "v0.0.43") == 0, "compareVersions strips v prefix")
        expect(AppUpdateChecker.compareVersions("0.0.10", "0.0.9") == 1, "compareVersions orders numeric components")
        expect(AppUpdateChecker.compareVersions("0.1.0", "0.0.99") == 1, "compareVersions orders minor > patch")
        let formattedNotes = AppUpdateChecker.formatReleaseNotes("## Header\n- **Bold** [Link](https://example.com)\n\n\nBody")
        expect(formattedNotes == "Header\n• Bold Link\n\nBody", "formatReleaseNotes cleans Markdown")
        expect(AppUpdateChecker.formatReleaseNotes(" \r\n ") == "", "formatReleaseNotes collapses blank notes")
        let bilingualBody = """
        ## Downloads

        Windows x64: [DeskPeer 0.0.48 installer](https://example.com/setup.exe)
        iOS (unsigned IPA): [DeskPeer 0.0.48 unsigned IPA](https://example.com/48.ipa)

        ### 中文

        - 修复双端在线状态。

        ### English

        - Fix asymmetric presence.
        """
        expect(AppUpdateChecker.formatReleaseNotes(bilingualBody, locale: "zh-Hans") == "• 修复双端在线状态。", "formatReleaseNotes selects Chinese section and strips Downloads")
        expect(AppUpdateChecker.formatReleaseNotes(bilingualBody, locale: "en-US") == "• Fix asymmetric presence.", "formatReleaseNotes selects English section and strips Downloads")
        expect(AppUpdateChecker.formatReleaseNotes("### 中文\n\n- 仅中文", locale: "en") == "• 仅中文", "formatReleaseNotes falls back to Chinese when English missing")
        expect(AppUpdateChecker.formatReleaseNotes("### English\n\n- English only", locale: "zh-Hans") == "• English only", "formatReleaseNotes falls back to English when Chinese missing")
        let verboseNotes = """
        ### 中文

        - 优化远程画面流畅度：
          - 内部收紧 `rawFramePacer` 为 `cap = 3`。
        - 新增跨公网远程开机。

        #### 技术细节
        - 新增 `internal/wol/l2_linux.go`。

        ### English

        - Improved frame smoothness:
          - Tightened `rawFramePacer` to `cap = 3`.
        - Added cross-network Wake-on-LAN.

        #### Technical Details
        - Added `internal/wol/l2_linux.go`.
        """
        expect(
            AppUpdateChecker.formatReleaseNotes(verboseNotes, locale: "zh-Hans") == "• 优化远程画面流畅度\n• 新增跨公网远程开机。",
            "formatReleaseNotes strips Chinese developer sub-bullets and technical details"
        )
        expect(
            AppUpdateChecker.formatReleaseNotes(verboseNotes, locale: "en-US") == "• Improved frame smoothness\n• Added cross-network Wake-on-LAN.",
            "formatReleaseNotes strips English developer sub-bullets and technical details"
        )
        let mockSums = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef *deskpeer-ios-0.0.44-unsigned.ipa\n"
        expect(
            AppUpdateChecker.parseSha256Sums(mockSums, assetName: "deskpeer-ios-0.0.44-unsigned.ipa") == "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
            "parseSha256Sums extracts IPA checksum"
        )
        let releaseJSON = Data("""
        [
          {"tag_name":"v0.0.45","draft":true,"prerelease":false,"assets":[{"name":"deskpeer-ios-0.0.45-unsigned.ipa","browser_download_url":"https://example.com/45.ipa"}]},
          {"tag_name":"v0.0.44","draft":false,"prerelease":false,"body":"### 更新\\n- 优化更新弹窗","html_url":"https://github.com/Syngnat/deskpeer/releases/tag/v0.0.44","assets":[{"name":"deskpeer-ios-0.0.44-unsigned.ipa","browser_download_url":"https://example.com/44.ipa","size":1234,"digest":"sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"}]}
        ]
        """.utf8)
        let pickedRelease = try AppUpdateChecker.selectLatestIosRelease(from: releaseJSON, currentVersion: "0.0.43")
        expect(
            pickedRelease?.version == "0.0.44" &&
            pickedRelease?.releaseNotes == "更新\n• 优化更新弹窗" &&
            pickedRelease?.size == 1234,
            "selectLatestIosRelease picks latest non-draft IPA with notes"
        )
        expect(try AppUpdateChecker.selectLatestIosRelease(from: releaseJSON, currentVersion: "0.0.44") == nil, "selectLatestIosRelease returns nil when up to date")
        let bilingualJSON = Data("""
        [
          {"tag_name":"v0.0.48","draft":false,"prerelease":false,"body":"## Downloads\\n\\nWindows x64: [Setup](https://example.com/setup.exe)\\n\\n### 中文\\n\\n- 中文条目\\n\\n### English\\n\\n- English item","assets":[{"name":"deskpeer-ios-0.0.48-unsigned.ipa","browser_download_url":"https://example.com/48.ipa","size":1234}]}
        ]
        """.utf8)
        expect(try AppUpdateChecker.selectLatestIosRelease(from: bilingualJSON, currentVersion: "0.0.47", locale: "zh-Hans")?.releaseNotes == "• 中文条目", "selectLatestIosRelease filters zh notes")
        expect(try AppUpdateChecker.selectLatestIosRelease(from: bilingualJSON, currentVersion: "0.0.47", locale: "en")?.releaseNotes == "• English item", "selectLatestIosRelease filters en notes")

        let bgMeta = BackgroundIpaDownloader.PendingDownloadMeta(
            version: "0.0.44",
            ipaName: "deskpeer-ios-0.0.44-unsigned.ipa",
            sha256: "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824",
            size: 5,
            ipaUrl: "https://example.com/44.ipa"
        )
        let bgMetaData = try BackgroundIpaDownloader.encodePendingMeta(bgMeta)
        expect(try BackgroundIpaDownloader.decodePendingMeta(bgMetaData) == bgMeta, "PendingDownloadMeta round-trips cleanly")
        let legacyMetaData = Data(#"{"version":"0.0.44","ipaName":"deskpeer-ios-0.0.44-unsigned.ipa","sha256":"2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824","size":5}"#.utf8)
        let decodedLegacyMeta = try BackgroundIpaDownloader.decodePendingMeta(legacyMetaData)
        let rel44 = AppReleaseInfo(
            version: "0.0.44",
            tag: "v0.0.44",
            ipaName: "deskpeer-ios-0.0.44-unsigned.ipa",
            ipaUrl: URL(string: "https://example.com/44.ipa")!,
            size: 5,
            sha256: "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
        )
        expect(bgMeta.matches(rel44) && decodedLegacyMeta.matches(rel44), "PendingDownloadMeta matches equivalent release")
        let rel44WrongUrl = AppReleaseInfo(
            version: "0.0.44",
            tag: "v0.0.44",
            ipaName: "deskpeer-ios-0.0.44-unsigned.ipa",
            ipaUrl: URL(string: "https://example.com/44-alt.ipa")!,
            size: 5,
            sha256: "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
        )
        expect(!bgMeta.matches(rel44WrongUrl), "PendingDownloadMeta rejects different ipaUrl")

        let bgDir = FileManager.default.temporaryDirectory.appendingPathComponent("deskpeer-bg-verify-\(UUID().uuidString)", isDirectory: true)
        defer { try? FileManager.default.removeItem(at: bgDir) }
        let bgDownloader = BackgroundIpaDownloader(sessionIdentifier: "top.syngnat.deskpeer.verify.\(UUID().uuidString)", updatesDirectoryURL: bgDir)
        try bgDownloader.saveResumeDataForTesting(Data("resume-plist-bytes".utf8), release: rel44)
        expect(bgDownloader.hasResumeData(for: rel44), "BackgroundIpaDownloader keeps matching resume data")
        expect(!bgDownloader.hasResumeData(for: rel44WrongUrl), "BackgroundIpaDownloader rejects mismatched release resume data")
        bgDownloader.cancelDownload()
        expect(!bgDownloader.hasResumeData(for: rel44), "cancelDownload clears persisted resume data")

        let resumableDir = FileManager.default.temporaryDirectory.appendingPathComponent("deskpeer-resumable-\(UUID().uuidString)", isDirectory: true)
        defer { try? FileManager.default.removeItem(at: resumableDir) }
        let sampleBytes = Data((0..<4096).map { UInt8(($0 * 17 + 5) & 0xff) })
        let sampleSha = SHA256.hash(data: sampleBytes).map { String(format: "%02x", $0) }.joined()
        let resumeSplit = (sampleBytes.count * 9) / 10
        final class ResumableStubURLProtocol: URLProtocol, @unchecked Sendable {
            nonisolated(unsafe) static var fullData = Data()
            nonisolated(unsafe) static var splitOffset = 0
            nonisolated(unsafe) static var callCount = 0
            nonisolated(unsafe) static var sawRangeHeader = ""

            override class func canInit(with request: URLRequest) -> Bool { true }
            override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }
            override func startLoading() {
                Self.callCount += 1
                let url = request.url!
                if Self.splitOffset == 0 {
                    let resp = HTTPURLResponse(
                        url: url,
                        statusCode: 200,
                        httpVersion: "HTTP/1.1",
                        headerFields: ["ETag": "\"ios-v1\"", "Content-Length": "\(Self.fullData.count)"]
                    )!
                    client?.urlProtocol(self, didReceive: resp, cacheStoragePolicy: .notAllowed)
                    client?.urlProtocol(self, didLoad: Self.fullData)
                    client?.urlProtocolDidFinishLoading(self)
                    return
                }
                if Self.callCount == 1 {
                    let resp = HTTPURLResponse(
                        url: url,
                        statusCode: 200,
                        httpVersion: "HTTP/1.1",
                        headerFields: ["ETag": "\"ios-v1\"", "Content-Length": "\(Self.fullData.count)"]
                    )!
                    client?.urlProtocol(self, didReceive: resp, cacheStoragePolicy: .notAllowed)
                    client?.urlProtocol(self, didLoad: Self.fullData.prefix(Self.splitOffset))
                    DispatchQueue.global().asyncAfter(deadline: .now() + 0.03) { [weak self] in
                        guard let self else { return }
                        self.client?.urlProtocol(self, didFailWithError: URLError(.networkConnectionLost))
                    }
                    return
                }
                Self.sawRangeHeader = request.value(forHTTPHeaderField: "Range") ?? ""
                let rest = Self.fullData.dropFirst(Self.splitOffset)
                let resp = HTTPURLResponse(
                    url: url,
                    statusCode: 206,
                    httpVersion: "HTTP/1.1",
                    headerFields: [
                        "ETag": "\"ios-v1\"",
                        "Content-Range": "bytes \(Self.splitOffset)-\(Self.fullData.count - 1)/\(Self.fullData.count)",
                        "Content-Length": "\(rest.count)"
                    ]
                )!
                client?.urlProtocol(self, didReceive: resp, cacheStoragePolicy: .notAllowed)
                client?.urlProtocol(self, didLoad: Data(rest))
                client?.urlProtocolDidFinishLoading(self)
            }
            override func stopLoading() {}
        }
        ResumableStubURLProtocol.fullData = sampleBytes
        ResumableStubURLProtocol.splitOffset = resumeSplit
        ResumableStubURLProtocol.callCount = 0
        ResumableStubURLProtocol.sawRangeHeader = ""

        let stubConfig = URLSessionConfiguration.ephemeral
        stubConfig.protocolClasses = [ResumableStubURLProtocol.self]
        let stubChecker = AppUpdateChecker(urlSession: URLSession(configuration: stubConfig))
        let resumeRelease = AppReleaseInfo(
            version: "0.0.51",
            tag: "v0.0.51",
            ipaName: "deskpeer-ios-0.0.51-unsigned.ipa",
            ipaUrl: URL(string: "https://example.com/51.ipa")!,
            size: Int64(sampleBytes.count),
            sha256: sampleSha
        )
        var firstFailed = false
        do {
            _ = try await stubChecker.downloadIpa(resumeRelease, updatesDirectory: resumableDir, maxAutoRetries: 0) { _ in }
        } catch {
            firstFailed = true
        }
        expect(firstFailed, "downloadIpa surfaces error on truncated first attempt when retries=0")
        let partFile = resumableDir.appendingPathComponent("deskpeer-ios-0.0.51-unsigned.ipa.part")
        let preservedSize = ((try? FileManager.default.attributesOfItem(atPath: partFile.path)[.size] as? NSNumber)?.intValue) ?? 0
        expect(preservedSize == resumeSplit, "downloadIpa preserves 90% partial file after network drop")

        let resumedFileURL = try await stubChecker.downloadIpa(resumeRelease, updatesDirectory: resumableDir, maxAutoRetries: 0) { _ in }
        expect(ResumableStubURLProtocol.sawRangeHeader == "bytes=\(resumeSplit)-", "downloadIpa sends exact Range header on retry")
        expect(try Data(contentsOf: resumedFileURL) == sampleBytes, "downloadIpa produces exact SHA-256 verified IPA after 90% resume")

        // Checksum mismatch removes corrupted .part/.meta files rather than preserving poisoned cache.
        ResumableStubURLProtocol.callCount = 99
        ResumableStubURLProtocol.splitOffset = 0
        let wrongShaRelease = AppReleaseInfo(
            version: "0.0.51",
            tag: "v0.0.51",
            ipaName: "deskpeer-ios-0.0.51-bad.ipa",
            ipaUrl: URL(string: "https://example.com/51-bad.ipa")!,
            size: Int64(sampleBytes.count),
            sha256: String(repeating: "0", count: 64)
        )
        var mismatchCaught = false
        do {
            _ = try await stubChecker.downloadIpa(wrongShaRelease, updatesDirectory: resumableDir, maxAutoRetries: 0) { _ in }
        } catch AppUpdateError.checksumMismatch {
            mismatchCaught = true
        }
        expect(mismatchCaught, "downloadIpa throws checksumMismatch when SHA-256 differs")
        expect(!FileManager.default.fileExists(atPath: resumableDir.appendingPathComponent("deskpeer-ios-0.0.51-bad.ipa.part").path), "downloadIpa cleans .part after checksumMismatch")

        let parsedRange = AppUpdateChecker.parseContentRange("bytes 900-999/1000")
        expect(parsedRange?.start == 900 && parsedRange?.end == 999 && parsedRange?.total == 1000, "parseContentRange handles valid 206 Content-Range")
        expect(AppUpdateChecker.parseContentRange("bytes 0-10/10") == nil, "parseContentRange rejects end >= total")
        expect(AppUpdateChecker.parseContentRange("bytes 0-0/0") == nil, "parseContentRange rejects total == 0")
        expect(AppUpdateChecker.parseContentRange("bytes 10-5/20") == nil, "parseContentRange rejects end < start")
        expect(AppUpdateChecker.parseContentRange("bytes 0-\(Int64.max)/*") == nil, "parseContentRange rejects Int64.max end")
        expect(!AppUpdateChecker.isStrongETag("W/\"weak\"") && !AppUpdateChecker.isStrongETag("w/\"weak\"") && !AppUpdateChecker.isStrongETag("") && AppUpdateChecker.isStrongETag("\"strong\""), "isStrongETag distinguishes strong and weak tags")

        // Safe update filename and default Application Support directory checks
        for unsafeName in ["", " ", ".", "..", "../evil.ipa", "sub/evil.ipa", "sub\\evil.ipa", "a..b.ipa", "bad\0.ipa"] {
            expect(!AppUpdateChecker.isSafeUpdateFileName(unsafeName), "isSafeUpdateFileName rejects \(unsafeName)")
            expect(AppUpdateChecker.resolveSafeUpdateFileURL(in: resumableDir, fileName: unsafeName) == nil, "resolveSafeUpdateFileURL rejects \(unsafeName)")
        }
        expect(AppUpdateChecker.resolveSafeUpdateFileURL(in: resumableDir, fileName: "deskpeer-ios-0.0.53-unsigned.ipa") != nil, "resolveSafeUpdateFileURL accepts safe ipa name")

        let defaultUpdatesDir = try AppUpdateChecker.defaultUpdatesDirectory()
        expect(defaultUpdatesDir.path.contains("Application Support") && defaultUpdatesDir.lastPathComponent == "deskpeer-updates", "defaultUpdatesDirectory uses Application Support/deskpeer-updates")
        let backupExcluded = (try? defaultUpdatesDir.resourceValues(forKeys: [.isExcludedFromBackupKey]).isExcludedFromBackup) ?? false
        expect(backupExcluded, "defaultUpdatesDirectory sets isExcludedFromBackup = true")

        // PendingDownloadMeta must NEVER treat nil == nil sha256 as a match
        let nilShaMeta = BackgroundIpaDownloader.PendingDownloadMeta(version: "0.0.53", ipaName: "a.ipa", sha256: nil, size: 10, ipaUrl: "https://example.com/a.ipa")
        let nilShaRelease = AppReleaseInfo(version: "0.0.53", tag: "v0.0.53", ipaName: "a.ipa", ipaUrl: URL(string: "https://example.com/a.ipa")!, size: 10, sha256: nil)
        expect(!nilShaMeta.matches(nilShaRelease), "PendingDownloadMeta never matches nil == nil sha256")

    }

    static func verifyUpdateHardening() async throws {
        let sampleBytes = updateSampleBytes
        let sampleSha = updateSampleSha
        let nilShaRelease = updateNilShaRelease
        let hardChecker = makeHardeningChecker()
        let resumableDir = FileManager.default.temporaryDirectory.appendingPathComponent("deskpeer-hardening-\(UUID().uuidString)", isDirectory: true)
        defer { try? FileManager.default.removeItem(at: resumableDir) }
        // 7a. checkForUpdate fails closed when release lacks both digest and SHA256SUMS
        HardeningStubURLProtocol.handler = { req, proto, client in
            let body = Data("""
            [{"tag_name":"v0.0.99","draft":false,"prerelease":false,"assets":[{"name":"deskpeer-ios-0.0.99-unsigned.ipa","browser_download_url":"https://example.com/99.ipa","size":100}]}]
            """.utf8)
            let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: ["Content-Type": "application/json"])!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: body)
            client.urlProtocolDidFinishLoading(proto)
        }
        var missingChecksumThrew = false
        do {
            _ = try await hardChecker.checkForUpdate(currentVersion: "0.0.50")
        } catch AppUpdateError.checksumMismatch {
            missingChecksumThrew = true
        }
        expect(missingChecksumThrew, "checkForUpdate fails closed with checksumMismatch when digest and SHA256SUMS are absent")

        // 7b. checkForUpdate does NOT swallow SHA256SUMS HTTP 500 error
        HardeningStubURLProtocol.handler = { req, proto, client in
            if req.url!.absoluteString.contains("SHA256SUMS") {
                let resp = HTTPURLResponse(url: req.url!, statusCode: 500, httpVersion: "HTTP/1.1", headerFields: nil)!
                client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
                client.urlProtocolDidFinishLoading(proto)
                return
            }
            let body = Data("""
            [{"tag_name":"v0.0.99","draft":false,"prerelease":false,"assets":[
              {"name":"deskpeer-ios-0.0.99-unsigned.ipa","browser_download_url":"https://example.com/99.ipa","size":100},
              {"name":"SHA256SUMS","browser_download_url":"https://example.com/SHA256SUMS","size":100}
            ]}]
            """.utf8)
            let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: ["Content-Type": "application/json"])!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: body)
            client.urlProtocolDidFinishLoading(proto)
        }
        var sumsHttp500Threw = false
        do {
            _ = try await hardChecker.checkForUpdate(currentVersion: "0.0.50")
        } catch AppUpdateError.network {
            sumsHttp500Threw = true
        }
        expect(sumsHttp500Threw, "checkForUpdate fails closed when SHA256SUMS fetch returns HTTP 500")

        // 7c. checkForUpdate resolves valid SHA256SUMS cleanly
        HardeningStubURLProtocol.handler = { req, proto, client in
            if req.url!.absoluteString.contains("SHA256SUMS") {
                let body = Data("\(sampleSha)  deskpeer-ios-0.0.99-unsigned.ipa\n".utf8)
                let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: nil)!
                client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
                client.urlProtocol(proto, didLoad: body)
                client.urlProtocolDidFinishLoading(proto)
                return
            }
            let body = Data("""
            [{"tag_name":"v0.0.99","draft":false,"prerelease":false,"assets":[
              {"name":"deskpeer-ios-0.0.99-unsigned.ipa","browser_download_url":"https://example.com/99.ipa","size":100},
              {"name":"SHA256SUMS","browser_download_url":"https://example.com/SHA256SUMS","size":100}
            ]}]
            """.utf8)
            let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: ["Content-Type": "application/json"])!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: body)
            client.urlProtocolDidFinishLoading(proto)
        }
        let resolvedRel = try await hardChecker.checkForUpdate(currentVersion: "0.0.50")
        expect(resolvedRel?.sha256 == sampleSha, "checkForUpdate resolves SHA256SUMS cleanly")

        // 7d. downloadIpa fails closed when sha256 is nil or ipaName is unsafe
        var nilShaDownloadThrew = false
        do {
            _ = try await hardChecker.downloadIpa(nilShaRelease, updatesDirectory: resumableDir, maxAutoRetries: 0) { _ in }
        } catch AppUpdateError.checksumMismatch {
            nilShaDownloadThrew = true
        }
        expect(nilShaDownloadThrew, "downloadIpa fails closed when release.sha256 is nil")

        let unsafeNameRelease = AppReleaseInfo(version: "0.0.53", tag: "v0.0.53", ipaName: "../escape.ipa", ipaUrl: URL(string: "https://example.com/escape.ipa")!, size: Int64(sampleBytes.count), sha256: sampleSha)
        var unsafeNameThrew = false
        do {
            _ = try await hardChecker.downloadIpa(unsafeNameRelease, updatesDirectory: resumableDir, maxAutoRetries: 0) { _ in }
        } catch AppUpdateError.downloadFailed {
            unsafeNameThrew = true
        }
        expect(unsafeNameThrew, "downloadIpa rejects path traversal ipaName")

        // 7e. Weak ETag skipped in If-Range (falls back to Last-Modified) + Accept-Encoding: identity + bounded sub-range 206
        let chunkDir = FileManager.default.temporaryDirectory.appendingPathComponent("deskpeer-subrange-\(UUID().uuidString)", isDirectory: true)
        defer { try? FileManager.default.removeItem(at: chunkDir) }
        try FileManager.default.createDirectory(at: chunkDir, withIntermediateDirectories: true)
        let chunkRel = AppReleaseInfo(
            version: "0.0.53",
            tag: "v0.0.53",
            ipaName: "chunk.ipa",
            ipaUrl: URL(string: "https://example.com/chunk.ipa")!,
            size: Int64(sampleBytes.count),
            sha256: sampleSha
        )
        let chunkPart = chunkDir.appendingPathComponent("chunk.ipa.part")
        let chunkMeta = chunkDir.appendingPathComponent("chunk.ipa.part.meta")
        try sampleBytes.prefix(1024).write(to: chunkPart)
        let lastModHeader = "Wed, 02 Dec 2026 10:00:00 GMT"
        try JSONEncoder().encode(AppUpdateChecker.PartMeta(
            url: chunkRel.ipaUrl.absoluteString,
            sha256: sampleSha,
            totalSize: Int64(sampleBytes.count),
            etag: "W/\"weak-tag\"",
            lastModified: lastModHeader
        )).write(to: chunkMeta)

        let headerBox = HeaderBox()
        HardeningStubURLProtocol.handler = { req, proto, client in
            headerBox.lock.lock()
            headerBox.count += 1
            headerBox.ifRanges.append(req.value(forHTTPHeaderField: "If-Range") ?? "")
            headerBox.encodings.append(req.value(forHTTPHeaderField: "Accept-Encoding") ?? "")
            headerBox.lock.unlock()
            let rng = req.value(forHTTPHeaderField: "Range") ?? "bytes=0-"
            let start = Int(rng.replacingOccurrences(of: "bytes=", with: "").replacingOccurrences(of: "-", with: "")) ?? 0
            let end = min(start + 1023, sampleBytes.count - 1)
            let slice = sampleBytes[start...end]
            let resp = HTTPURLResponse(
                url: req.url!,
                statusCode: 206,
                httpVersion: "HTTP/1.1",
                headerFields: [
                    "ETag": "W/\"weak-tag\"",
                    "Last-Modified": lastModHeader,
                    "Content-Range": "bytes \(start)-\(end)/\(sampleBytes.count)",
                    "Content-Length": "\(slice.count)"
                ]
            )!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: Data(slice))
            client.urlProtocolDidFinishLoading(proto)
        }
        let chunkedURL = try await hardChecker.downloadIpa(chunkRel, updatesDirectory: chunkDir, maxAutoRetries: 0, retryBackoffMs: []) { _ in }
        expect(try Data(contentsOf: chunkedURL) == sampleBytes, "downloadIpa completes across 3 bounded 206 sub-range chunks with 0 retries")
        expect(headerBox.count == 3, "expected 3 bounded 206 sub-range requests")
        expect(headerBox.ifRanges.first == lastModHeader, "weak ETag falls back to Last-Modified in If-Range")
        expect(headerBox.encodings.allSatisfy { $0 == "identity" }, "downloadIpa sends Accept-Encoding: identity")

        // 7f. Corrupt 100%-sized .part auto-recovers by clearing and downloading fresh once
        let corruptDir = FileManager.default.temporaryDirectory.appendingPathComponent("deskpeer-corrupt-\(UUID().uuidString)", isDirectory: true)
        defer { try? FileManager.default.removeItem(at: corruptDir) }
        try FileManager.default.createDirectory(at: corruptDir, withIntermediateDirectories: true)
        let corruptRel = AppReleaseInfo(
            version: "0.0.53",
            tag: "v0.0.53",
            ipaName: "recover.ipa",
            ipaUrl: URL(string: "https://example.com/recover.ipa")!,
            size: Int64(sampleBytes.count),
            sha256: sampleSha
        )
        try Data(repeating: 0xAB, count: sampleBytes.count).write(to: corruptDir.appendingPathComponent("recover.ipa.part"))
        try JSONEncoder().encode(AppUpdateChecker.PartMeta(
            url: corruptRel.ipaUrl.absoluteString,
            sha256: sampleSha,
            totalSize: Int64(sampleBytes.count)
        )).write(to: corruptDir.appendingPathComponent("recover.ipa.part.meta"))
        HardeningStubURLProtocol.handler = { req, proto, client in
            let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: ["Content-Length": "\(sampleBytes.count)"])!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: sampleBytes)
            client.urlProtocolDidFinishLoading(proto)
        }
        let recoveredURL = try await hardChecker.downloadIpa(corruptRel, updatesDirectory: corruptDir, maxAutoRetries: 0) { _ in }
        expect(try Data(contentsOf: recoveredURL) == sampleBytes, "downloadIpa auto-recovers corrupt 100%-sized .part by downloading fresh")

        // 7g. 206 strong ETag mismatch & 416 expectedSize mismatch discard .part and restart cleanly
        let mismatchDir = FileManager.default.temporaryDirectory.appendingPathComponent("deskpeer-mismatch-\(UUID().uuidString)", isDirectory: true)
        defer { try? FileManager.default.removeItem(at: mismatchDir) }
        try FileManager.default.createDirectory(at: mismatchDir, withIntermediateDirectories: true)
        let mismatchRel = AppReleaseInfo(
            version: "0.0.53",
            tag: "v0.0.53",
            ipaName: "etag-mismatch.ipa",
            ipaUrl: URL(string: "https://example.com/etag-mismatch.ipa")!,
            size: Int64(sampleBytes.count),
            sha256: sampleSha
        )
        try sampleBytes.prefix(1024).write(to: mismatchDir.appendingPathComponent("etag-mismatch.ipa.part"))
        try JSONEncoder().encode(AppUpdateChecker.PartMeta(
            url: mismatchRel.ipaUrl.absoluteString,
            sha256: sampleSha,
            totalSize: Int64(sampleBytes.count),
            etag: "\"old-strong\""
        )).write(to: mismatchDir.appendingPathComponent("etag-mismatch.ipa.part.meta"))
        let mismatchCounter = HeaderBox()
        HardeningStubURLProtocol.handler = { req, proto, client in
            mismatchCounter.lock.lock()
            mismatchCounter.count += 1
            let n = mismatchCounter.count
            mismatchCounter.lock.unlock()
            if n == 1 {
                let resp = HTTPURLResponse(
                    url: req.url!,
                    statusCode: 206,
                    httpVersion: "HTTP/1.1",
                    headerFields: [
                        "ETag": "\"new-strong\"",
                        "Content-Range": "bytes 1024-\(sampleBytes.count - 1)/\(sampleBytes.count)"
                    ]
                )!
                client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
                client.urlProtocol(proto, didLoad: Data(sampleBytes.dropFirst(1024)))
                client.urlProtocolDidFinishLoading(proto)
                return
            }
            let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: ["ETag": "\"new-strong\"", "Content-Length": "\(sampleBytes.count)"])!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: sampleBytes)
            client.urlProtocolDidFinishLoading(proto)
        }
        let etagRecovered = try await hardChecker.downloadIpa(mismatchRel, updatesDirectory: mismatchDir, maxAutoRetries: 0) { _ in }
        let etagRecoveredData = try Data(contentsOf: etagRecovered)
        expect(mismatchCounter.count == 2 && etagRecoveredData == sampleBytes, "downloadIpa discards stale .part on 206 strong ETag mismatch and restarts cleanly")

        // 7g-2. 416 with total mismatching release.size discards .part and downloads fresh cleanly
        let mismatch416Rel = AppReleaseInfo(
            version: "0.0.53",
            tag: "v0.0.53",
            ipaName: "range416-mismatch.ipa",
            ipaUrl: URL(string: "https://example.com/range416-mismatch.ipa")!,
            size: Int64(sampleBytes.count),
            sha256: sampleSha
        )
        let halfBytes = sampleBytes.prefix(2048)
        try halfBytes.write(to: mismatchDir.appendingPathComponent("range416-mismatch.ipa.part"))
        try JSONEncoder().encode(AppUpdateChecker.PartMeta(
            url: mismatch416Rel.ipaUrl.absoluteString,
            sha256: sampleSha,
            totalSize: Int64(sampleBytes.count)
        )).write(to: mismatchDir.appendingPathComponent("range416-mismatch.ipa.part.meta"))
        let counter416 = HeaderBox()
        HardeningStubURLProtocol.handler = { req, proto, client in
            counter416.lock.lock()
            counter416.count += 1
            let n = counter416.count
            counter416.lock.unlock()
            if n == 1 && req.value(forHTTPHeaderField: "Range") != nil {
                let resp = HTTPURLResponse(
                    url: req.url!,
                    statusCode: 416,
                    httpVersion: "HTTP/1.1",
                    headerFields: ["Content-Range": "bytes */\(halfBytes.count)"]
                )!
                client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
                client.urlProtocolDidFinishLoading(proto)
                return
            }
            let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: ["Content-Length": "\(sampleBytes.count)"])!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: sampleBytes)
            client.urlProtocolDidFinishLoading(proto)
        }
        let recovered416 = try await hardChecker.downloadIpa(mismatch416Rel, updatesDirectory: mismatchDir, maxAutoRetries: 0) { _ in }
        let recovered416Data = try Data(contentsOf: recovered416)
        expect(counter416.count == 2 && recovered416Data == sampleBytes, "downloadIpa rejects 416 when total mismatches expectedSize and downloads fresh")

        // 7h. Max bytes cap rejects oversized download and cleans .part
        var maxBytesThrew = false
        HardeningStubURLProtocol.handler = { req, proto, client in
            let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: nil)!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: sampleBytes)
            client.urlProtocolDidFinishLoading(proto)
        }
        let cappedRel = AppReleaseInfo(version: "0.0.53", tag: "v0.0.53", ipaName: "capped.ipa", ipaUrl: URL(string: "https://example.com/capped.ipa")!, size: 0, sha256: sampleSha)
        do {
            _ = try await hardChecker.downloadIpa(cappedRel, updatesDirectory: mismatchDir, maxAutoRetries: 0, maxBytes: 1024) { _ in }
        } catch AppUpdateError.downloadFailed {
            maxBytesThrew = true
        }
        expect(maxBytesThrew, "downloadIpa enforces maxBytes cap on streamed body")

        // 7i. Task cancellation cleans .part/.meta and throws CancellationError
        let cancelDir = FileManager.default.temporaryDirectory.appendingPathComponent("deskpeer-cancel-\(UUID().uuidString)", isDirectory: true)
        defer { try? FileManager.default.removeItem(at: cancelDir) }
        let cancelRel = AppReleaseInfo(version: "0.0.53", tag: "v0.0.53", ipaName: "cancel.ipa", ipaUrl: URL(string: "https://example.com/cancel.ipa")!, size: Int64(sampleBytes.count), sha256: sampleSha)
        HardeningStubURLProtocol.handler = { req, proto, client in
            let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: ["Content-Length": "\(sampleBytes.count)"])!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: sampleBytes.prefix(512))
            DispatchQueue.global().asyncAfter(deadline: .now() + 0.4) {
                client.urlProtocol(proto, didFailWithError: URLError(.cancelled))
            }
        }
        let cancelTask = Task {
            try await hardChecker.downloadIpa(cancelRel, updatesDirectory: cancelDir, maxAutoRetries: 2, retryBackoffMs: []) { _ in }
        }
        try await Task.sleep(nanoseconds: 50_000_000)
        cancelTask.cancel()
        var cancelledCleanly = false
        do {
            _ = try await cancelTask.value
        } catch is CancellationError {
            cancelledCleanly = true
        }
        expect(cancelledCleanly, "downloadIpa throws CancellationError on Task cancellation")
        expect(!FileManager.default.fileExists(atPath: cancelDir.appendingPathComponent("cancel.ipa.part").path), "downloadIpa cleans .part on cancellation")

    }

    static func verifyBackgroundDownloader() async throws {
        let sampleBytes = updateSampleBytes
        let sampleSha = updateSampleSha
        let lastModHeader = updateLastModHeader
        let nilShaRelease = updateNilShaRelease
        let hardChecker = makeHardeningChecker()
        // 7j. BackgroundIpaDownloader fail-closed missing meta/sha256, 403 expired resume retry, and cancel+restart task ID isolation
        let bgHardDir = FileManager.default.temporaryDirectory.appendingPathComponent("deskpeer-bghard-\(UUID().uuidString)", isDirectory: true)
        defer { try? FileManager.default.removeItem(at: bgHardDir) }
        let bgSessionConfig = URLSessionConfiguration.ephemeral
        bgSessionConfig.protocolClasses = [HardeningStubURLProtocol.self]
        let bgHard = BackgroundIpaDownloader(
            sessionIdentifier: "top.syngnat.deskpeer.bghard.\(UUID().uuidString)",
            updatesDirectoryURL: bgHardDir,
            sessionConfiguration: bgSessionConfig
        )
        defer { bgHard.invalidate() }

        final class EventCollector: @unchecked Sendable {
            let lock = NSLock()
            var events: [BackgroundIpaDownloader.Event] = []
            var semaphore = DispatchSemaphore(value: 0)
            func push(_ e: BackgroundIpaDownloader.Event) {
                lock.lock()
                events.append(e)
                lock.unlock()
                semaphore.signal()
            }
            func reset() {
                lock.lock()
                events.removeAll()
                semaphore = DispatchSemaphore(value: 0)
                lock.unlock()
            }
            func waitUntil(timeout: TimeInterval = 5.0, predicate: ([BackgroundIpaDownloader.Event]) -> Bool) -> [BackgroundIpaDownloader.Event] {
                let deadline = Date().addingTimeInterval(timeout)
                while Date() < deadline {
                    lock.lock()
                    let snapshot = events
                    lock.unlock()
                    if predicate(snapshot) {
                        return snapshot
                    }
                    _ = semaphore.wait(timeout: .now() + 0.05)
                }
                lock.lock()
                defer { lock.unlock() }
                return events
            }
        }
        let collector = EventCollector()
        bgHard.setEventHandler { collector.push($0) }

        // Fail closed when release.sha256 is nil
        bgHard.startDownload(release: nilShaRelease)
        let nilEvents = collector.waitUntil { $0.contains { if case .failed = $0 { return true }; return false } }
        expect(nilEvents.contains { if case .failed = $0 { return true }; return false }, "BackgroundIpaDownloader fails closed when release.sha256 is nil")

        // Fail closed when pending-download.json is missing on didFinishDownloadingTo
        collector.reset()
        let orphanTmp = bgHardDir.appendingPathComponent("orphan.tmp")
        try FileManager.default.createDirectory(at: bgHardDir, withIntermediateDirectories: true)
        try sampleBytes.write(to: orphanTmp)
        let dummySession = URLSession(configuration: .ephemeral)
        let dummyTask = dummySession.downloadTask(with: URL(string: "https://example.com/orphan.ipa")!)
        bgHard.urlSession(dummySession, downloadTask: dummyTask, didFinishDownloadingTo: orphanTmp)
        let orphanEvents = collector.waitUntil { $0.contains { if case .failed = $0 { return true }; return false } }
        expect(orphanEvents.contains { if case .failed = $0 { return true }; return false }, "BackgroundIpaDownloader fails closed when pending metadata is missing")
        expect(!FileManager.default.fileExists(atPath: orphanTmp.path), "BackgroundIpaDownloader deletes file when pending metadata is missing")
        dummySession.invalidateAndCancel()

        // Cancel + immediate restart ignores superseded/cancelled task callbacks and completes new download cleanly
        collector.reset()
        let bgRel = AppReleaseInfo(
            version: "0.0.53",
            tag: "v0.0.53",
            ipaName: "deskpeer-ios-0.0.53-unsigned.ipa",
            ipaUrl: URL(string: "https://example.com/bg53.ipa")!,
            size: Int64(sampleBytes.count),
            sha256: sampleSha
        )
        let bgReqCounter = HeaderBox()
        let firstBgStartedBox = HeaderBox()
        HardeningStubURLProtocol.handler = { req, proto, client in
            bgReqCounter.lock.lock()
            bgReqCounter.count += 1
            let n = bgReqCounter.count
            bgReqCounter.lock.unlock()
            if n == 1 {
                let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: ["Content-Length": "\(sampleBytes.count)"])!
                client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
                client.urlProtocol(proto, didLoad: sampleBytes.prefix(256))
                firstBgStartedBox.lock.lock()
                firstBgStartedBox.count = 1
                firstBgStartedBox.lock.unlock()
                DispatchQueue.global().asyncAfter(deadline: .now() + 0.15) {
                    client.urlProtocol(proto, didFailWithError: URLError(.cancelled))
                }
                return
            }
            let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: ["Content-Length": "\(sampleBytes.count)"])!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: sampleBytes)
            client.urlProtocolDidFinishLoading(proto)
        }
        bgHard.startDownload(release: bgRel)
        for _ in 0..<60 {
            let started = firstBgStartedBox.lock.withLock { firstBgStartedBox.count > 0 }
            if started { break }
            try await Task.sleep(nanoseconds: 20_000_000)
        }
        bgHard.cancelDownload()
        bgHard.startDownload(release: bgRel)
        let restartEvents = collector.waitUntil { evs in
            evs.contains { if case .completed = $0 { return true }; return false }
        }
        let completedURL: URL? = restartEvents.compactMap {
            if case .completed(let u, _) = $0 { return u }
            return nil
        }.first
        expect(completedURL != nil && (try? Data(contentsOf: completedURL!)) == sampleBytes, "BackgroundIpaDownloader cancel + immediate restart completes cleanly without old task interference")
        expect(!restartEvents.contains { if case .failed = $0 { return true }; return false }, "cancelled old task must not emit .failed after restart")

        // Expired resumeData returning HTTP 403 triggers single fresh retry and completes
        let bg403Dir = FileManager.default.temporaryDirectory.appendingPathComponent("deskpeer-bg403-\(UUID().uuidString)", isDirectory: true)
        defer { try? FileManager.default.removeItem(at: bg403Dir) }
        let bg403Config = URLSessionConfiguration.ephemeral
        bg403Config.protocolClasses = [HardeningStubURLProtocol.self]
        let bg403 = BackgroundIpaDownloader(
            sessionIdentifier: "top.syngnat.deskpeer.bg403.\(UUID().uuidString)",
            updatesDirectoryURL: bg403Dir,
            sessionConfiguration: bg403Config
        )
        defer { bg403.invalidate() }
        collector.reset()
        bg403.setEventHandler { collector.push($0) }

        let rel403 = AppReleaseInfo(
            version: "0.0.54",
            tag: "v0.0.54",
            ipaName: "deskpeer-ios-0.0.54-unsigned.ipa",
            ipaUrl: URL(string: "https://example.com/bg54-fresh.ipa")!,
            size: Int64(sampleBytes.count),
            sha256: sampleSha
        )
        // Create a real URLSession resumeData blob pointing to an expired URL, then return 403 on resume and 200 on fresh retry.
        let stageCounter = HeaderBox()
        HardeningStubURLProtocol.handler = { req, proto, client in
            stageCounter.lock.lock()
            stageCounter.count += 1
            let n = stageCounter.count
            stageCounter.lock.unlock()
            if n == 1 {
                let resp = HTTPURLResponse(
                    url: req.url!,
                    statusCode: 200,
                    httpVersion: "HTTP/1.1",
                    headerFields: [
                        "ETag": "\"s3-v1\"",
                        "Accept-Ranges": "bytes",
                        "Content-Length": "\(sampleBytes.count)"
                    ]
                )!
                client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
                client.urlProtocol(proto, didLoad: sampleBytes.prefix(1024))
                DispatchQueue.global().asyncAfter(deadline: .now() + 0.05) {
                    client.urlProtocol(proto, didFailWithError: URLError(.networkConnectionLost))
                }
                return
            }
            if n == 2 {
                let resp = HTTPURLResponse(url: req.url!, statusCode: 403, httpVersion: "HTTP/1.1", headerFields: ["Content-Type": "application/xml"])!
                client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
                client.urlProtocol(proto, didLoad: Data("<Error><Code>AccessDenied</Code></Error>".utf8))
                client.urlProtocolDidFinishLoading(proto)
                return
            }
            let resp = HTTPURLResponse(url: req.url!, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: ["Content-Length": "\(sampleBytes.count)"])!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: sampleBytes)
            client.urlProtocolDidFinishLoading(proto)
        }
        bg403.startDownload(release: rel403)
        let firstFailEvents = collector.waitUntil { evs in
            evs.contains { if case .failed = $0 { return true }; return false }
        }
        expect(firstFailEvents.contains { if case .failed = $0 { return true }; return false }, "first drop emits failed")
        if bg403.hasResumeData(for: rel403) {
            collector.reset()
            bg403.startDownload(release: rel403)
            let retry403Events = collector.waitUntil { evs in
                evs.contains { if case .completed = $0 { return true }; return false }
            }
            let file403: URL? = retry403Events.compactMap {
                if case .completed(let u, _) = $0 { return u }
                return nil
            }.first
            expect(file403 != nil && (try? Data(contentsOf: file403!)) == sampleBytes, "BackgroundIpaDownloader auto-retries fresh URL once when saved resumeData hits HTTP 403")
            expect(stageCounter.count == 3, "expected 3 requests (initial drop + 403 resume + fresh 200 retry)")
        } else {
            // Even if ephemeral URLProtocol did not produce OS resumeData, explicitly verify 403 fallback path via a valid synthetic plist.
            let fakeTemp = FileManager.default.temporaryDirectory.appendingPathComponent("deskpeer-fake-resume-\(UUID().uuidString).tmp")
            try sampleBytes.prefix(512).write(to: fakeTemp)
            defer { try? FileManager.default.removeItem(at: fakeTemp) }
            let plistDict: [String: Any] = [
                "NSURLSessionResumeInfoVersion": 2,
                "NSURLSessionDownloadURL": rel403.ipaUrl.absoluteString,
                "NSURLSessionResumeBytesReceived": 512,
                "NSURLSessionResumeInfoTempFileName": fakeTemp.lastPathComponent,
                "NSURLSessionResumeEntityTag": "\"s3-v1\""
            ]
            let syntheticResume = try PropertyListSerialization.data(fromPropertyList: plistDict, format: .binary, options: 0)
            try bg403.saveResumeDataForTesting(syntheticResume, release: rel403)
            collector.reset()
            bg403.startDownload(release: rel403)
            let retry403Events = collector.waitUntil { evs in
                evs.contains { if case .completed = $0 { return true }; return false }
            }
            let file403: URL? = retry403Events.compactMap {
                if case .completed(let u, _) = $0 { return u }
                return nil
            }.first
            expect(file403 != nil && (try? Data(contentsOf: file403!)) == sampleBytes, "BackgroundIpaDownloader auto-retries fresh URL once when resumeData hits HTTP 403")
            expect(stageCounter.count == 3, "expected 3 requests in synthetic 403 fallback path (drop + 403 resume + fresh 200 retry)")
        }

        // Verify empty string etag == "" still falls back to non-empty lastModified in If-Range
        let emptyEtagDir = FileManager.default.temporaryDirectory.appendingPathComponent("deskpeer-emptyetag-\(UUID().uuidString)", isDirectory: true)
        defer { try? FileManager.default.removeItem(at: emptyEtagDir) }
        try FileManager.default.createDirectory(at: emptyEtagDir, withIntermediateDirectories: true)
        let emptyEtagRel = AppReleaseInfo(
            version: "0.0.55",
            tag: "v0.0.55",
            ipaName: "empty-etag.ipa",
            ipaUrl: URL(string: "https://example.com/empty-etag.ipa")!,
            size: Int64(sampleBytes.count),
            sha256: sampleSha
        )
        try sampleBytes.prefix(1024).write(to: emptyEtagDir.appendingPathComponent("empty-etag.ipa.part"))
        try JSONEncoder().encode(AppUpdateChecker.PartMeta(
            url: emptyEtagRel.ipaUrl.absoluteString,
            sha256: sampleSha,
            totalSize: Int64(sampleBytes.count),
            etag: "",
            lastModified: lastModHeader
        )).write(to: emptyEtagDir.appendingPathComponent("empty-etag.ipa.part.meta"))
        let emptyEtagHeaders = HeaderBox()
        HardeningStubURLProtocol.handler = { req, proto, client in
            emptyEtagHeaders.lock.withLock {
                emptyEtagHeaders.ifRanges.append(req.value(forHTTPHeaderField: "If-Range") ?? "")
            }
            let rest = sampleBytes.dropFirst(1024)
            let resp = HTTPURLResponse(
                url: req.url!,
                statusCode: 206,
                httpVersion: "HTTP/1.1",
                headerFields: [
                    "Content-Range": "bytes 1024-\(sampleBytes.count - 1)/\(sampleBytes.count)",
                    "Content-Length": "\(rest.count)"
                ]
            )!
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: Data(rest))
            client.urlProtocolDidFinishLoading(proto)
        }
        let emptyEtagURL = try await hardChecker.downloadIpa(emptyEtagRel, updatesDirectory: emptyEtagDir, maxAutoRetries: 0) { _ in }
        let emptyEtagData = try Data(contentsOf: emptyEtagURL)
        expect(emptyEtagData == sampleBytes && emptyEtagHeaders.ifRanges.first == lastModHeader, "empty etag falls back to non-empty Last-Modified in If-Range")

    }

    static func verifyParallelIpaDownloadAndErrors() async throws {
        let hardChecker = makeHardeningChecker()
        // 7l. Parallel multi-range IPA download, segmented resume, and progress-resetting retries
        let parPayload: Data = {
            var buf = [UInt8](repeating: 0, count: 256 * 1024)
            for i in 0..<buf.count {
                buf[i] = UInt8((i &* 41 &+ (i / 251) &+ 9) & 0xFF)
            }
            return Data(buf)
        }()
        let parSha = SHA256.hash(data: parPayload).map { String(format: "%02x", $0) }.joined()
        let parDir = FileManager.default.temporaryDirectory.appendingPathComponent("deskpeer-par-\(UUID().uuidString)", isDirectory: true)
        defer { try? FileManager.default.removeItem(at: parDir) }
        final class ParallelProbeStats: @unchecked Sendable {
            let lock = NSLock()
            var rangeRequests = 0
            var failMiddle = false
            var resumedBytesServed = 0
            var flakyRequests = 0
        }
        let parStats = ParallelProbeStats()
        HardeningStubURLProtocol.handler = { req, proto, client in
            let rangeHdr = req.value(forHTTPHeaderField: "Range")
            if let rangeHdr, rangeHdr.hasPrefix("bytes=") {
                let spec = String(rangeHdr.dropFirst(6))
                let parts = spec.split(separator: "-", maxSplits: 1, omittingEmptySubsequences: false)
                let start = Int(parts[0]) ?? 0
                let end = (parts.count > 1 && !parts[1].isEmpty) ? (Int(parts[1]) ?? (parPayload.count - 1)) : (parPayload.count - 1)
                let shouldFail = parStats.lock.withLock { () -> Bool in
                    parStats.rangeRequests += 1
                    return parStats.failMiddle && start >= 64 * 1024 && start < 128 * 1024
                }
                if shouldFail {
                    let resp = HTTPURLResponse(url: req.url!, statusCode: 502, httpVersion: "HTTP/1.1", headerFields: ["Content-Length": "0"])!
                    client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
                    client.urlProtocolDidFinishLoading(proto)
                    return
                }
                let slice = Data(parPayload[start...end])
                parStats.lock.withLock {
                    if !parStats.failMiddle {
                        parStats.resumedBytesServed += slice.count
                    }
                }
                let resp = HTTPURLResponse(
                    url: req.url!,
                    statusCode: 206,
                    httpVersion: "HTTP/1.1",
                    headerFields: [
                        "Accept-Ranges": "bytes",
                        "ETag": "\"ios-par-v1\"",
                        "Content-Range": "bytes \(start)-\(end)/\(parPayload.count)",
                        "Content-Length": "\(slice.count)"
                    ]
                )!
                client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
                client.urlProtocol(proto, didLoad: slice)
                client.urlProtocolDidFinishLoading(proto)
            } else {
                let resp = HTTPURLResponse(
                    url: req.url!,
                    statusCode: 200,
                    httpVersion: "HTTP/1.1",
                    headerFields: [
                        "Accept-Ranges": "bytes",
                        "ETag": "\"ios-par-v1\"",
                        "Content-Length": "\(parPayload.count)"
                    ]
                )!
                client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
                if parStats.lock.withLock({ parStats.failMiddle }) {
                    client.urlProtocol(proto, didLoad: Data(parPayload.prefix(64 * 1024)))
                    DispatchQueue.global().asyncAfter(deadline: .now() + 0.08) {
                        client.urlProtocol(proto, didLoad: Data(parPayload.dropFirst(64 * 1024)))
                        client.urlProtocolDidFinishLoading(proto)
                    }
                } else {
                    client.urlProtocol(proto, didLoad: parPayload)
                    client.urlProtocolDidFinishLoading(proto)
                }
            }
        }

        let parRel = AppReleaseInfo(
            version: "0.0.57",
            tag: "v0.0.57",
            ipaName: "parallel.ipa",
            ipaUrl: URL(string: "https://example.com/parallel.ipa")!,
            size: Int64(parPayload.count),
            sha256: parSha
        )
        let parFile = try await hardChecker.downloadIpa(
            parRel,
            updatesDirectory: parDir,
            maxAutoRetries: 0,
            concurrency: 4,
            parallelThresholdBytes: 64 * 1024,
            chunkSizeBytes: 64 * 1024
        ) { _ in }
        expect(try Data(contentsOf: parFile) == parPayload, "parallel multi-range IPA matches exact payload and SHA-256")
        expect(parStats.lock.withLock { parStats.rangeRequests } >= 3, "parallel IPA download issued concurrent Range requests")

        // Segmented failure + resume only missing chunks
        let segRel = AppReleaseInfo(
            version: "0.0.57",
            tag: "v0.0.57",
            ipaName: "segmented.ipa",
            ipaUrl: URL(string: "https://example.com/segmented.ipa")!,
            size: Int64(parPayload.count),
            sha256: parSha
        )
        parStats.lock.withLock {
            parStats.failMiddle = true
            parStats.resumedBytesServed = 0
        }
        var segFailed = false
        do {
            _ = try await hardChecker.downloadIpa(
                segRel,
                updatesDirectory: parDir,
                maxAutoRetries: 0,
                concurrency: 4,
                parallelThresholdBytes: 64 * 1024,
                chunkSizeBytes: 64 * 1024
            ) { _ in }
        } catch {
            segFailed = true
        }
        expect(segFailed, "segmented download surfaces error when middle chunk fails with maxAutoRetries=0")
        let segMetaURL = parDir.appendingPathComponent("segmented.ipa.part.meta")
        let segMeta = try? JSONDecoder().decode(AppUpdateChecker.PartMeta.self, from: Data(contentsOf: segMetaURL))
        expect(segMeta?.segmented == true && !(segMeta?.completedRanges ?? []).isEmpty, "segmented failure persists completedRanges metadata")

        parStats.lock.withLock {
            parStats.failMiddle = false
            parStats.resumedBytesServed = 0
        }
        let segResumedFile = try await hardChecker.downloadIpa(
            segRel,
            updatesDirectory: parDir,
            maxAutoRetries: 0,
            concurrency: 4,
            parallelThresholdBytes: 64 * 1024,
            chunkSizeBytes: 64 * 1024
        ) { _ in }
        expect(try Data(contentsOf: segResumedFile) == parPayload, "segmented resume produces exact full IPA")
        expect(parStats.lock.withLock { parStats.resumedBytesServed } < parPayload.count, "segmented resume downloads only missing bytes")

        // Progress-resetting retries survive 5 drops with maxAutoRetries=2
        let flakyPayload: Data = {
            var buf = [UInt8](repeating: 0, count: 440 * 1024)
            for i in 0..<buf.count {
                buf[i] = UInt8((i &* 17 &+ (i / 131) &+ 5) & 0xFF)
            }
            return Data(buf)
        }()
        let flakySha = SHA256.hash(data: flakyPayload).map { String(format: "%02x", $0) }.joined()
        let dropEvery = 80 * 1024
        HardeningStubURLProtocol.handler = { req, proto, client in
            parStats.lock.withLock { parStats.flakyRequests += 1 }
            let start: Int
            if let rng = req.value(forHTTPHeaderField: "Range"), rng.hasPrefix("bytes=") {
                start = Int(rng.dropFirst(6).split(separator: "-", maxSplits: 1).first ?? "0") ?? 0
            } else {
                start = 0
            }
            let end = min(start + dropEvery, flakyPayload.count)
            let slice = Data(flakyPayload[start..<end])
            let resp: HTTPURLResponse
            if start == 0 {
                resp = HTTPURLResponse(
                    url: req.url!,
                    statusCode: 200,
                    httpVersion: "HTTP/1.1",
                    headerFields: ["ETag": "\"ios-flaky\"", "Content-Length": "\(flakyPayload.count)"]
                )!
            } else {
                resp = HTTPURLResponse(
                    url: req.url!,
                    statusCode: 206,
                    httpVersion: "HTTP/1.1",
                    headerFields: [
                        "ETag": "\"ios-flaky\"",
                        "Content-Range": "bytes \(start)-\(flakyPayload.count - 1)/\(flakyPayload.count)",
                        "Content-Length": "\(flakyPayload.count - start)"
                    ]
                )!
            }
            client.urlProtocol(proto, didReceive: resp, cacheStoragePolicy: .notAllowed)
            client.urlProtocol(proto, didLoad: slice)
            if end < flakyPayload.count {
                DispatchQueue.global().asyncAfter(deadline: .now() + 0.02) {
                    client.urlProtocol(proto, didFailWithError: URLError(.networkConnectionLost))
                }
            } else {
                client.urlProtocolDidFinishLoading(proto)
            }
        }
        let flakyRel = AppReleaseInfo(
            version: "0.0.57",
            tag: "v0.0.57",
            ipaName: "flaky.ipa",
            ipaUrl: URL(string: "https://example.com/flaky.ipa")!,
            size: Int64(flakyPayload.count),
            sha256: flakySha
        )
        let flakyFile = try await hardChecker.downloadIpa(
            flakyRel,
            updatesDirectory: parDir,
            maxAutoRetries: 2,
            retryBackoffMs: [5],
            concurrency: 1
        ) { _ in }
        expect(try Data(contentsOf: flakyFile) == flakyPayload, "progress-resetting retries survive 5 mid-stream drops with maxAutoRetries=2")
        expect(parStats.lock.withLock { parStats.flakyRequests } >= 6, "flaky download completed across >= 6 requests")

        let shaFile = FileManager.default.temporaryDirectory.appendingPathComponent("deskpeer-verify-\(UUID().uuidString).bin")
        defer { try? FileManager.default.removeItem(at: shaFile) }
        try Data("hello".utf8).write(to: shaFile)
        expect(try BackgroundIpaDownloader.verifyFileSha256(at: shaFile, expected: "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"), "verifyFileSha256 accepts matching digest")
        expect(!(try BackgroundIpaDownloader.verifyFileSha256(at: shaFile, expected: "0000000000000000000000000000000000000000000000000000000000000000")), "verifyFileSha256 rejects wrong digest")

        expect(
            SignalErrorFormatter.format("target device is offline").contains("未连接到信令服务器"),
            "SignalErrorFormatter translates target device is offline"
        )
        expect(
            SignalErrorFormatter.format("identity is incomplete").contains("重启 DeskPeer 即可自动重建"),
            "SignalErrorFormatter translates identity is incomplete"
        )
        expect(
            SignalErrorFormatter.format("Session security verification failed (DTLS fingerprint mismatch).").contains("请重启本机和目标电脑上的 DeskPeer"),
            "SignalErrorFormatter translates DTLS fingerprint mismatch"
        )
        expect(
            SignalErrorFormatter.format("Remote device authentication expired. Sign in again on the target PC.").contains("请在目标电脑上重新登录"),
            "SignalErrorFormatter translates remote auth expired"
        )
        expect(
            SignalErrorFormatter.format("target device has no encryption key").contains("请重启对方电脑上的 DeskPeer"),
            "SignalErrorFormatter translates missing encryption key"
        )
        expect(SignalErrorFormatter.format(nil) == "信令服务返回错误", "SignalErrorFormatter handles nil")

        let validVerifyId = SecureMessageCrypto.generateIdentity()
        let otherVerifyId = SecureMessageCrypto.generateIdentity()
        expect(SecureMessageCrypto.isValidIdentity(validVerifyId), "isValidIdentity accepts generated identity")
        expect(!SecureMessageCrypto.isValidIdentity(GeneratedIdentity(ed25519Private: "", ed25519Public: "", x25519Private: "", x25519Public: "", createdAt: 0)), "isValidIdentity rejects zero identity")
        expect(!SecureMessageCrypto.isValidIdentity(GeneratedIdentity(ed25519Private: validVerifyId.ed25519Private, ed25519Public: otherVerifyId.ed25519Public, x25519Private: validVerifyId.x25519Private, x25519Public: validVerifyId.x25519Public, createdAt: 0)), "isValidIdentity rejects mismatched public key")
        let brokenVerifyStore = InMemorySecureStore(
            identity: GeneratedIdentity(ed25519Private: "", ed25519Public: "", x25519Private: "", x25519Public: "", createdAt: 0)
        )
        expect(SecureMessageCrypto.isValidIdentity(brokenVerifyStore.loadOrCreateIdentity()), "InMemorySecureStore recovers invalid identity")

    }
}
