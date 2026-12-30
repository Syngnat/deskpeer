package top.syngnat.deskpeer.core.session

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.asCoroutineDispatcher
import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import top.syngnat.deskpeer.core.model.DecodedFileFrame
import top.syngnat.deskpeer.core.model.Device
import top.syngnat.deskpeer.core.model.FileComplete
import top.syngnat.deskpeer.core.model.FileManifest
import top.syngnat.deskpeer.core.model.FileTransferCodec
import top.syngnat.deskpeer.core.model.FileTransferPaths
import top.syngnat.deskpeer.core.model.FileTransferWire
import top.syngnat.deskpeer.core.model.FsEntry
import top.syngnat.deskpeer.core.model.FsListAssembler
import top.syngnat.deskpeer.core.model.FsMessage
import top.syngnat.deskpeer.core.model.FsRoot
import top.syngnat.deskpeer.core.model.Permissions
import top.syngnat.deskpeer.core.model.SessionAcceptPayload
import top.syngnat.deskpeer.core.model.SessionKind
import top.syngnat.deskpeer.core.model.Wire
import java.io.ByteArrayInputStream
import java.io.File
import java.io.RandomAccessFile
import java.nio.file.Files
import java.security.MessageDigest
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicLong
import java.util.concurrent.atomic.AtomicReference

class FileManagerControllerTest {
    @get:Rule
    val tempFolder = TemporaryFolder()

    @Test
    fun filesSessionRequestOmitsVideoAndUsesFilesOnlyPermissions() {
        val target = Device(id = "target-1", name = "Workstation", platform = "windows")
        val payload = buildSessionRequestPayload(
            guest = false,
            pin = null,
            target = target,
            sessionId = "sess-files-1",
            localDeviceId = "ctrl-1",
            capabilities = listOf("keyboard"),
            videoCodecs = listOf("av1", "vp9", "vp8"),
            videoCodec = "auto",
            transport = "p2p",
            sessionKind = SessionKind.FILES,
        )
        assertEquals(SessionKind.FILES, payload.sessionKind)
        assertTrue(Wire.CAPABILITY_FILES in payload.capabilities)
        assertNull(payload.videoCodecs)
        assertNull(payload.videoCodec)
        assertEquals(Permissions.filesOnly(), payload.requestedPermissions)

        // Older host responding with desktop (even headless=true) must be rejected for files session.
        assertTrue(isFilesAcceptCompatible(true, SessionAcceptPayload(accepted = true, headless = true, sessionKind = SessionKind.FILES)))
        assertFalse(isFilesAcceptCompatible(true, SessionAcceptPayload(accepted = true, headless = true, sessionKind = SessionKind.DESKTOP)))
        assertFalse(isFilesAcceptCompatible(true, SessionAcceptPayload(accepted = true, headless = false, sessionKind = null)))
        assertTrue(isFilesAcceptCompatible(false, SessionAcceptPayload(accepted = true, sessionKind = SessionKind.DESKTOP)))
    }

    @Test
    fun chunkedListResponsesReassembleInOrderAndDropStaleRequests() = runBlocking {
        val dlDir = tempFolder.newFolder("downloads")
        val sentFs = CopyOnWriteArrayList<FsMessage>()
        val controller = newController(dlDir = dlDir, sentFs = sentFs)
        try {
            controller.onFsChannelOpen()
            // Simulate agent hello
            controller.handleFsRawMessage(
                FsMessage(
                    type = FileTransferWire.FS_MSG_HELLO,
                    ok = true,
                    platform = "windows",
                    deviceName = "WinPC",
                    separator = "\\",
                    homeDir = "C:\\Users\\Alice",
                    downloadDir = "C:\\Users\\Alice\\Downloads",
                    roots = listOf(
                        FsRoot(id = "all_disks", label = "All Disks", path = "", kind = "all"),
                        FsRoot(id = "home", label = "Home", path = "C:\\Users\\Alice", kind = "quick"),
                    ),
                ).encode(),
            )
            val autoListReq = sentFs.last { it.type == FileTransferWire.FS_MSG_LIST }
            assertEquals("C:\\Users\\Alice", autoListReq.path)
            val reqId = autoListReq.requestId!!

            // Deliver 3 chunks out of order (0, 2, 1)
            controller.handleFsRawMessage(
                FsMessage(
                    type = FileTransferWire.FS_MSG_LIST,
                    requestId = reqId,
                    path = "C:\\Users\\Alice",
                    parent = "C:\\Users",
                    ok = true,
                    chunkIdx = 0,
                    chunkCnt = 3,
                    entries = listOf(FsEntry(name = "Docs", path = "C:\\Users\\Alice\\Docs", isDir = true)),
                ).encode(),
            )
            // Not complete yet -> still loading
            assertTrue(controller.state.value.remotePane.loading)

            controller.handleFsRawMessage(
                FsMessage(
                    type = FileTransferWire.FS_MSG_LIST,
                    requestId = reqId,
                    path = "C:\\Users\\Alice",
                    parent = "C:\\Users",
                    ok = true,
                    chunkIdx = 2,
                    chunkCnt = 3,
                    entries = listOf(FsEntry(name = "z.txt", path = "C:\\Users\\Alice\\z.txt", isDir = false, size = 10L)),
                ).encode(),
            )
            assertTrue(controller.state.value.remotePane.loading)

            controller.handleFsRawMessage(
                FsMessage(
                    type = FileTransferWire.FS_MSG_LIST,
                    requestId = reqId,
                    path = "C:\\Users\\Alice",
                    parent = "C:\\Users",
                    ok = true,
                    chunkIdx = 1,
                    chunkCnt = 3,
                    entries = listOf(FsEntry(name = "a.txt", path = "C:\\Users\\Alice\\a.txt", isDir = false, size = 5L)),
                ).encode(),
            )
            val remote = controller.state.value.remotePane
            assertFalse(remote.loading)
            assertEquals(listOf("Docs", "a.txt", "z.txt"), remote.entries.map { it.name })
            assertEquals(listOf("All", "C:", "Users", "Alice"), remote.breadcrumbs.map { it.label })

            // Navigate to another folder; stale response with old reqId must be ignored
            controller.navigateRemote("C:\\Users\\Alice\\Docs")
            controller.handleFsRawMessage(
                FsMessage(
                    type = FileTransferWire.FS_MSG_LIST,
                    requestId = reqId,
                    path = "C:\\Users\\Alice",
                    ok = true,
                    entries = listOf(FsEntry(name = "stale.txt", path = "C:\\Users\\Alice\\stale.txt")),
                ).encode(),
            )
            assertTrue(controller.state.value.remotePane.loading)
        } finally {
            controller.close()
        }
    }

    @Test
    fun breadcrumbsParseWindowsUncAndPosixPaths() {
        val winCrumbs = FileTransferPaths.buildBreadcrumbs("C:\\Users\\Alice\\Downloads", "\\")
        assertEquals(
            listOf("" to "All", "C:\\" to "C:", "C:\\Users" to "Users", "C:\\Users\\Alice" to "Alice", "C:\\Users\\Alice\\Downloads" to "Downloads"),
            winCrumbs.map { it.path to it.label },
        )

        val driveRoot = FileTransferPaths.buildBreadcrumbs("D:\\", "\\")
        assertEquals(listOf("" to "All", "D:\\" to "D:"), driveRoot.map { it.path to it.label })

        val unc = FileTransferPaths.buildBreadcrumbs("\\\\fileserver\\share\\team\\q4", "\\")
        assertEquals(
            listOf("" to "All", "\\\\fileserver\\share" to "\\\\fileserver\\share", "\\\\fileserver\\share\\team" to "team", "\\\\fileserver\\share\\team\\q4" to "q4"),
            unc.map { it.path to it.label },
        )

        val posix = FileTransferPaths.buildBreadcrumbs("/Users/alice/Documents", "/")
        assertEquals(
            listOf("" to "All", "/Users" to "Users", "/Users/alice" to "alice", "/Users/alice/Documents" to "Documents"),
            posix.map { it.path to it.label },
        )

        val posixRoot = FileTransferPaths.buildBreadcrumbs("/", "/")
        assertEquals(listOf("" to "All", "/" to "/"), posixRoot.map { it.path to it.label })

        val empty = FileTransferPaths.buildBreadcrumbs("", "/")
        assertEquals(listOf("" to "All"), empty.map { it.path to it.label })
    }

    @Test
    fun safeRelPathAndReceiverRejectTraversalAndNeverTrustRemoteDestDir() {
        val badPaths = listOf(
            "",
            "/",
            "/etc/passwd",
            "../secret.txt",
            "sub/../../escape.txt",
            "a\\b.txt",
            "C:/Windows/win.ini",
            "sub/",
            "CON",
            "sub/NUL.txt",
            (1..17).joinToString("/") { "d$it" },
        )
        for (bad in badPaths) {
            assertThrows("expected safeRelPath to reject '$bad'", IllegalArgumentException::class.java) {
                FileTransferPaths.safeRelPath(bad)
            }
        }
        assertEquals("project/src/main.kt", FileTransferPaths.safeRelPath("project/src/main.kt"))

        // Receiver must ignore untrusted manifest.destDir and save strictly inside approved dir
        val approvedDir = tempFolder.newFolder("approved")
        val forbiddenDir = tempFolder.newFolder("forbidden")
        val receiver = FileTransferReceiver(baseDir = approvedDir)
        try {
            val content = "hello secure world".toByteArray(Charsets.UTF_8)
            val sha = sha256Hex(content)
            val id = Wire.newId()
            val manifest = FileManifest(
                id = id,
                name = "note.txt",
                size = content.size.toLong(),
                sha256 = sha,
                destDir = forbiddenDir.absolutePath, // attacker-supplied dest_dir
                relPath = "sub/note.txt",
            )
            assertTrue(receiver.handle(FileTransferCodec.encodeManifest(manifest)).isSuccess)
            assertTrue(receiver.handle(FileTransferCodec.encodeChunk(id, 0L, content)).isSuccess)
            val done = receiver.handle(FileTransferCodec.encodeComplete(FileComplete(id))).getOrThrow()!!
            assertEquals("complete", done.type)
            val savedFile = File(done.path)
            assertTrue(savedFile.canonicalPath.startsWith(approvedDir.canonicalPath))
            assertFalse(File(forbiddenDir, "sub/note.txt").exists())
            assertEquals("hello secure world", savedFile.readText())

            // Traversal relPath must be rejected by receiver
            val evilManifest = manifest.copy(id = Wire.newId(), relPath = "../evil.txt")
            assertTrue(receiver.handle(FileTransferCodec.encodeManifest(evilManifest)).isFailure)
        } finally {
            receiver.close()
        }
    }

    @Test
    fun downloadAckMapsApprovedLocalDirCreatesEmptyDirsAndHandlesOutOfOrderFrames() = runBlocking {
        val defaultDl = tempFolder.newFolder("default_dl")
        val customLocalDir = tempFolder.newFolder("chosen_local")
        val sentFs = CopyOnWriteArrayList<FsMessage>()
        val controller = newController(dlDir = defaultDl, sentFs = sentFs)
        try {
            controller.onFsChannelOpen()
            controller.onFilesChannelOpen()
            controller.navigateLocal(customLocalDir.absolutePath)
            waitUntil { controller.state.value.localPane.currentPath == customLocalDir.absolutePath }

            // Populate remote pane and select a folder
            controller.handleFsRawMessage(
                FsMessage(
                    type = FileTransferWire.FS_MSG_LIST,
                    path = "/remote",
                    ok = true,
                    entries = listOf(FsEntry(name = "proj", path = "/remote/proj", isDir = true)),
                ).encode(),
            )
            controller.toggleRemoteSelect("/remote/proj")
            controller.downloadSelectedRemoteToLocal()

            val dlReq = sentFs.last { it.type == FileTransferWire.FS_MSG_DOWNLOAD }
            val tid = dlReq.transferId!!
            assertEquals(listOf("/remote/proj"), dlReq.paths)

            // Simulate cross-channel race: file #1 arrives BEFORE download_ack!
            val data1 = "file-one-bytes".toByteArray(Charsets.UTF_8)
            val id1 = Wire.newId()
            controller.handleFilesBinaryFrame(
                FileTransferCodec.encodeManifest(
                    FileManifest(
                        id = id1,
                        name = "one.txt",
                        size = data1.size.toLong(),
                        sha256 = sha256Hex(data1),
                        relPath = "proj/one.txt",
                        transferId = tid,
                    ),
                ),
            )
            controller.handleFilesBinaryFrame(FileTransferCodec.encodeChunk(id1, 0L, data1))
            controller.handleFilesBinaryFrame(FileTransferCodec.encodeComplete(FileComplete(id1)))

            // Must NOT prematurely mark COMPLETED before download_ack arrives
            assertEquals(TransferStatus.ACTIVE, controller.state.value.transfers.first { it.id == tid }.status)

            // Now download_ack arrives with 2 files + 1 empty dir
            val data2 = "second-file".toByteArray(Charsets.UTF_8)
            controller.handleFsRawMessage(
                FsMessage(
                    type = FileTransferWire.FS_MSG_DOWNLOAD_ACK,
                    requestId = dlReq.requestId,
                    transferId = tid,
                    ok = true,
                    fileCount = 2,
                    totalBytes = (data1.size + data2.size).toLong(),
                    emptyDirs = listOf("proj/empty_sub"),
                ).encode(),
            )
            assertTrue(File(customLocalDir, "proj/empty_sub").isDirectory)
            assertEquals(TransferStatus.ACTIVE, controller.state.value.transfers.first { it.id == tid }.status)

            // Deliver file #2
            val id2 = Wire.newId()
            controller.handleFilesBinaryFrame(
                FileTransferCodec.encodeManifest(
                    FileManifest(
                        id = id2,
                        name = "two.txt",
                        size = data2.size.toLong(),
                        sha256 = sha256Hex(data2),
                        relPath = "proj/two.txt",
                        transferId = tid,
                    ),
                ),
            )
            controller.handleFilesBinaryFrame(FileTransferCodec.encodeChunk(id2, 0L, data2))
            controller.handleFilesBinaryFrame(FileTransferCodec.encodeComplete(FileComplete(id2)))

            val finishedTask = controller.state.value.transfers.first { it.id == tid }
            assertEquals(TransferStatus.COMPLETED, finishedTask.status)
            assertEquals(2, finishedTask.completedFiles)
            assertEquals("file-one-bytes", File(customLocalDir, "proj/one.txt").readText())
            assertEquals("second-file", File(customLocalDir, "proj/two.txt").readText())
            assertFalse(File(defaultDl, "proj/one.txt").exists())
        } finally {
            controller.close()
        }
    }

    @Test
    fun uploadLocalFolderAndExternalSourceSendsValidFramesWithDestDirAndRelPath() = runBlocking {
        val localRoot = tempFolder.newFolder("local_src")
        val subDir = File(localRoot, "pkg/sub").apply { mkdirs() }
        val sampleFile = File(subDir, "hello.txt").apply { writeText("upload-payload-123") }
        val emptyDir = File(localRoot, "pkg/empty").apply { mkdirs() }
        assertTrue(emptyDir.isDirectory)

        val remoteReceiverDir = tempFolder.newFolder("remote_rx")
        val remoteRx = FileTransferReceiver(baseDir = remoteReceiverDir)
        val sentFs = CopyOnWriteArrayList<FsMessage>()
        val receivedManifests = CopyOnWriteArrayList<FileManifest>()
        val controller = FileManagerController(
            localFs = JvmLocalFsProvider(downloadDir = localRoot),
            isClosed = { false },
            isFsOpen = { true },
            isFilesOpen = { true },
            sendFsRaw = { bytes -> sentFs.add(FsMessage.decode(bytes)); true },
            sendFilesBinary = { frame ->
                val decoded = FileTransferCodec.decode(frame)
                if (decoded is DecodedFileFrame.Manifest) {
                    receivedManifests.add(decoded.manifest)
                }
                remoteRx.handle(frame).isSuccess
            },
            filesBufferedAmount = { 0L },
            ioDispatcher = Dispatchers.IO,
            syncIncomingForTest = true,
        )
        try {
            controller.onFsChannelOpen()
            controller.onFilesChannelOpen()
            controller.handleFsRawMessage(
                FsMessage(
                    type = FileTransferWire.FS_MSG_LIST,
                    path = "/remote/inbox",
                    ok = true,
                    entries = emptyList(),
                ).encode(),
            )
            controller.navigateLocal(localRoot.absolutePath)
            waitUntil { controller.state.value.localPane.entries.any { it.name == "pkg" } }

            controller.toggleLocalSelect(File(localRoot, "pkg").absolutePath)
            controller.uploadSelectedLocalToRemote()

            waitUntil { controller.state.value.transfers.any { it.status == TransferStatus.COMPLETED } }
            val uploadedManifest = receivedManifests.single()
            assertEquals("/remote/inbox", uploadedManifest.destDir)
            assertEquals("pkg/sub/hello.txt", uploadedManifest.relPath)
            assertTrue(uploadedManifest.transferId!!.isNotBlank())
            assertEquals("upload-payload-123", File(remoteReceiverDir, "pkg/sub/hello.txt").readText())
            assertTrue(sentFs.any { it.type == FileTransferWire.FS_MSG_MKDIR && it.name == "empty" })

            // External SAF source upload
            val extBytes = "from-saf-picker".toByteArray(Charsets.UTF_8)
            controller.uploadExternalFiles(
                listOf(
                    ExternalUploadSource(
                        name = "picked.bin",
                        size = extBytes.size.toLong(),
                        openStream = { ByteArrayInputStream(extBytes) },
                    ),
                ),
            )
            waitUntil { controller.state.value.transfers.count { it.status == TransferStatus.COMPLETED } == 2 }
            assertEquals("from-saf-picker", File(remoteReceiverDir, "picked.bin").readText())

            // Clear completed removes finished tasks
            controller.clearCompletedTransfers()
            assertTrue(controller.state.value.transfers.isEmpty())
            assertEquals(sampleFile.length(), uploadedManifest.size)
        } finally {
            controller.close()
            remoteRx.close()
        }
    }

    @Test
    fun cancelDownloadSendsCancelTransferAndFilterSelectAllWorks() = runBlocking {
        val dlDir = tempFolder.newFolder("dl_cancel")
        File(dlDir, "alpha.txt").writeText("a")
        File(dlDir, "beta.txt").writeText("b")
        File(dlDir, "gamma.md").writeText("g")
        val sentFs = CopyOnWriteArrayList<FsMessage>()
        val controller = newController(dlDir = dlDir, sentFs = sentFs)
        try {
            controller.onFsChannelOpen()
            controller.onFilesChannelOpen()
            waitUntil { controller.state.value.localPane.entries.size == 3 }

            // Filter + Select All only selects matching entries
            controller.setLocalFilter(".txt")
            assertEquals(listOf("alpha.txt", "beta.txt"), controller.state.value.localPane.filteredEntries.map { it.name })
            controller.toggleLocalSelectAll()
            assertEquals(2, controller.state.value.localPane.selectedPaths.size)
            controller.toggleLocalSelectAll()
            assertTrue(controller.state.value.localPane.selectedPaths.isEmpty())

            // Start remote download and cancel it
            controller.handleFsRawMessage(
                FsMessage(
                    type = FileTransferWire.FS_MSG_LIST,
                    path = "/remote",
                    ok = true,
                    entries = listOf(FsEntry(name = "big.iso", path = "/remote/big.iso", size = 1_000_000L)),
                ).encode(),
            )
            controller.toggleRemoteSelect("/remote/big.iso")
            controller.downloadSelectedRemoteToLocal()
            val tid = controller.state.value.transfers.first().id
            controller.cancelTransfer(tid)

            assertEquals(TransferStatus.CANCELED, controller.state.value.transfers.first { it.id == tid }.status)
            assertTrue(sentFs.any { it.type == FileTransferWire.FS_MSG_CANCEL_TRANSFER && it.transferId == tid })
            controller.toggleQueueExpanded()
            assertTrue(controller.state.value.queueExpanded)
            controller.clearCompletedTransfers()
            assertTrue(controller.state.value.transfers.isEmpty())
        } finally {
            controller.close()
        }
    }

    @Test
    fun fsListAssemblerEvictsOldPendingAssembliesAtCapacity() {
        val assembler = FsListAssembler(maxPending = 2)
        assertNull(assembler.add(FsMessage(type = "list", requestId = "r1", chunkIdx = 0, chunkCnt = 2, entries = listOf(FsEntry(name = "1a")))))
        assertNull(assembler.add(FsMessage(type = "list", requestId = "r2", chunkIdx = 0, chunkCnt = 2, entries = listOf(FsEntry(name = "2a")))))
        assertNull(assembler.add(FsMessage(type = "list", requestId = "r3", chunkIdx = 0, chunkCnt = 2, entries = listOf(FsEntry(name = "3a")))))
        val r2 = assembler.add(FsMessage(type = "list", requestId = "r2", chunkIdx = 1, chunkCnt = 2, entries = listOf(FsEntry(name = "2b"))))
        assertEquals(listOf("2a", "2b"), r2?.map { it.name })
        assertEquals(1, assembler.pendingCount())

        // Oversized chunkCnt (> MAX_CHUNKS) must be dropped cleanly without OOM or leaking pending state
        val capped = FsListAssembler()
        assertNull(
            capped.add(
                FsMessage(
                    type = "list",
                    requestId = "huge",
                    chunkIdx = 0,
                    chunkCnt = FsListAssembler.MAX_CHUNKS + 1,
                    entries = listOf(FsEntry(name = "boom")),
                ),
            ),
        )
        assertEquals(0, capped.pendingCount())
        assertNull(
            capped.add(
                FsMessage(
                    type = "list",
                    requestId = "oob",
                    chunkIdx = 2,
                    chunkCnt = 2,
                    entries = listOf(FsEntry(name = "oob")),
                ),
            ),
        )
        assertEquals(0, capped.pendingCount())
    }

    @Test
    fun incomingFsAndFilesFramesRunOffCallerThreadInStrictFifoOrder() = runBlocking {
        val dlDir = tempFolder.newFolder("async_dl")
        val executor = Executors.newSingleThreadExecutor { r -> Thread(r, "fm-io-worker") }
        val ioDisp = executor.asCoroutineDispatcher()
        val emptyDirThread = AtomicReference<String>()
        val delegateFs = JvmLocalFsProvider(downloadDir = dlDir)
        val instrumentedFs = object : LocalFsProvider by delegateFs {
            override fun createEmptySubDirs(baseDir: File, relPaths: List<String>): Result<Unit> {
                emptyDirThread.set(Thread.currentThread().name)
                return delegateFs.createEmptySubDirs(baseDir, relPaths)
            }
        }
        val sentFs = CopyOnWriteArrayList<FsMessage>()
        val controller = FileManagerController(
            localFs = instrumentedFs,
            isClosed = { false },
            isFsOpen = { true },
            isFilesOpen = { true },
            sendFsRaw = { bytes -> sentFs.add(FsMessage.decode(bytes)); true },
            sendFilesBinary = { true },
            filesBufferedAmount = { 0L },
            ioDispatcher = ioDisp,
            syncIncomingForTest = false,
        )
        try {
            controller.onFsChannelOpen()
            controller.onFilesChannelOpen()
            controller.handleFsRawMessage(
                FsMessage(
                    type = FileTransferWire.FS_MSG_LIST,
                    path = "/remote",
                    ok = true,
                    entries = listOf(FsEntry(name = "dir", path = "/remote/dir", isDir = true)),
                ).encode(),
            )
            controller.drainIncoming()
            controller.toggleRemoteSelect("/remote/dir")
            controller.downloadSelectedRemoteToLocal()
            val tid = sentFs.last { it.type == FileTransferWire.FS_MSG_DOWNLOAD }.transferId!!

            val payload = "ordered-fifo-payload".toByteArray(Charsets.UTF_8)
            val fid = Wire.newId()
            // Enqueue ack + manifest + chunk + complete rapidly on caller thread
            controller.handleFsRawMessage(
                FsMessage(
                    type = FileTransferWire.FS_MSG_DOWNLOAD_ACK,
                    transferId = tid,
                    ok = true,
                    fileCount = 1,
                    totalBytes = payload.size.toLong(),
                    emptyDirs = listOf("dir/empty"),
                ).encode(),
            )
            controller.handleFilesBinaryFrame(
                FileTransferCodec.encodeManifest(
                    FileManifest(
                        id = fid,
                        name = "f.txt",
                        size = payload.size.toLong(),
                        sha256 = sha256Hex(payload),
                        relPath = "dir/f.txt",
                        transferId = tid,
                    ),
                ),
            )
            controller.handleFilesBinaryFrame(FileTransferCodec.encodeChunk(fid, 0L, payload))
            controller.handleFilesBinaryFrame(FileTransferCodec.encodeComplete(FileComplete(fid)))
            controller.drainIncoming()

            assertTrue("expected fm-io-worker thread, got ${emptyDirThread.get()}", emptyDirThread.get().orEmpty().startsWith("fm-io-worker"))
            assertNotEquals(Thread.currentThread().name, emptyDirThread.get())
            assertTrue(File(dlDir, "dir/empty").isDirectory)
            assertEquals("ordered-fifo-payload", File(dlDir, "dir/f.txt").readText())
            assertEquals(TransferStatus.COMPLETED, controller.state.value.transfers.first { it.id == tid }.status)
        } finally {
            controller.close()
            ioDisp.close()
            executor.shutdownNow()
        }
    }

    @Test
    fun uploadBackpressureAbortsImmediatelyAndPartFilesCleanUpOnFilesChannelClosed() = runBlocking {
        val localDir = tempFolder.newFolder("bp_local")
        val file1 = File(localDir, "f1.bin").apply { writeBytes(ByteArray(4096) { 0x55 }) }
        val file2 = File(localDir, "f2.bin").apply { writeBytes(ByteArray(1024) { 0x66 }) }
        val filesOpen = AtomicBoolean(true)
        val buffered = AtomicLong(FileTransferWire.MAX_BUFFERED_BYTES + 4096L)
        val manifestSent = AtomicBoolean(false)
        val sentFs = CopyOnWriteArrayList<FsMessage>()
        val controller = FileManagerController(
            localFs = JvmLocalFsProvider(downloadDir = localDir),
            isClosed = { false },
            isFsOpen = { true },
            isFilesOpen = { filesOpen.get() },
            sendFsRaw = { bytes -> sentFs.add(FsMessage.decode(bytes)); true },
            sendFilesBinary = { frame ->
                if (FileTransferCodec.decode(frame) is DecodedFileFrame.Manifest) {
                    manifestSent.set(true)
                }
                filesOpen.get()
            },
            filesBufferedAmount = { buffered.get() },
            ioDispatcher = Dispatchers.IO,
            syncIncomingForTest = false,
        )
        try {
            controller.onFsChannelOpen()
            controller.onFilesChannelOpen()
            controller.handleFsRawMessage(
                FsMessage(type = FileTransferWire.FS_MSG_LIST, path = "/remote", ok = true, entries = emptyList()).encode(),
            )
            controller.drainIncoming()
            waitUntil { controller.state.value.localPane.entries.size >= 2 }

            // Start an active download with an in-progress .part file on disk
            val dlTid = Wire.newId()
            val dlFileId = Wire.newId()
            val dlBytes = "partial-download-content".toByteArray(Charsets.UTF_8)
            controller.handleFilesBinaryFrame(
                FileTransferCodec.encodeManifest(
                    FileManifest(
                        id = dlFileId,
                        name = "incoming.bin",
                        size = dlBytes.size.toLong(),
                        sha256 = sha256Hex(dlBytes),
                        transferId = dlTid,
                    ),
                ),
            )
            controller.drainIncoming()
            assertTrue("expected .part file created", localDir.listFiles()?.any { it.name.endsWith(".part") } == true)

            // Queue two uploads; first blocks inside backpressure loop after manifest
            controller.toggleLocalSelect(file1.absolutePath)
            controller.uploadSelectedLocalToRemote()
            controller.toggleLocalSelect(file2.absolutePath)
            controller.uploadSelectedLocalToRemote()
            waitUntil { manifestSent.get() }

            // Drop files channel: backpressure loop must abort immediately (no hang!) and fail all tasks
            filesOpen.set(false)
            buffered.set(0L)
            controller.onFilesChannelClosed()
            controller.drainIncoming()

            waitUntil(timeoutMs = 2_000L) {
                controller.state.value.transfers.size == 3 &&
                    controller.state.value.transfers.all { it.status == TransferStatus.FAILED }
            }
            assertFalse(controller.state.value.filesReady)
            assertTrue(controller.state.value.bannerIsError)
            assertTrue("expected .part files cleaned up", localDir.listFiles()?.none { it.name.endsWith(".part") } == true)
        } finally {
            controller.close()
        }
    }

    @Test
    fun downloadFailureLateDownloadAckFalseAndControlErrorFailTaskWithoutBannerStorm() = runBlocking {
        val dlDir = tempFolder.newFolder("dl_fail")
        val sentFs = CopyOnWriteArrayList<FsMessage>()
        val controller = newController(dlDir = dlDir, sentFs = sentFs)
        try {
            controller.onFsChannelOpen()
            controller.onFilesChannelOpen()
            controller.handleFsRawMessage(
                FsMessage(
                    type = FileTransferWire.FS_MSG_LIST,
                    path = "/remote",
                    ok = true,
                    entries = listOf(FsEntry(name = "bundle", path = "/remote/bundle", isDir = true)),
                ).encode(),
            )

            // Part A: Receiver chunk error marks task FAILED, cancels remote, and absorbs trailing chunks without "unknown file id" spam
            controller.toggleRemoteSelect("/remote/bundle")
            controller.downloadSelectedRemoteToLocal()
            val tid1 = sentFs.last { it.type == FileTransferWire.FS_MSG_DOWNLOAD }.transferId!!
            val f1 = Wire.newId()
            val data = "abcdef".toByteArray(Charsets.UTF_8)
            controller.handleFilesBinaryFrame(
                FileTransferCodec.encodeManifest(
                    FileManifest(
                        id = f1,
                        name = "one.txt",
                        size = data.size.toLong(),
                        sha256 = sha256Hex(data),
                        relPath = "bundle/one.txt",
                        transferId = tid1,
                    ),
                ),
            )
            // Send bad offset chunk -> triggers CHUNK_OUT_OF_ORDER + recordRejected(f1)
            controller.handleFilesBinaryFrame(FileTransferCodec.encodeChunk(f1, 99L, data))
            val failedTask1 = controller.state.value.transfers.first { it.id == tid1 }
            assertEquals(TransferStatus.FAILED, failedTask1.status)
            assertTrue(sentFs.any { it.type == FileTransferWire.FS_MSG_CANCEL_TRANSFER && it.transferId == tid1 })
            val firstErrorBanner = controller.state.value.bannerMessage
            assertNotNull(firstErrorBanner)

            // Trailing in-flight chunks & complete for f1 must be absorbed silently (NO "unknown file id" error banner!)
            controller.dismissBanner()
            controller.handleFilesBinaryFrame(FileTransferCodec.encodeChunk(f1, 0L, data))
            controller.handleFilesBinaryFrame(FileTransferCodec.encodeComplete(FileComplete(f1)))
            assertNull("trailing chunks of failed file must not spam banners", controller.state.value.bannerMessage)

            // Part B: Late download_ack(ok=false) AFTER ackReceived==true still fails the active task
            controller.toggleRemoteSelect("/remote/bundle")
            controller.downloadSelectedRemoteToLocal()
            val tid2 = sentFs.last { it.type == FileTransferWire.FS_MSG_DOWNLOAD }.transferId!!
            controller.handleFsRawMessage(
                FsMessage(
                    type = FileTransferWire.FS_MSG_DOWNLOAD_ACK,
                    transferId = tid2,
                    ok = true,
                    fileCount = 2,
                    totalBytes = 100L,
                ).encode(),
            )
            assertEquals(TransferStatus.ACTIVE, controller.state.value.transfers.first { it.id == tid2 }.status)
            controller.handleFsRawMessage(
                FsMessage(
                    type = FileTransferWire.FS_MSG_DOWNLOAD_ACK,
                    transferId = tid2,
                    ok = false,
                    error = "mid-folder read permission denied",
                ).encode(),
            )
            val failedTask2 = controller.state.value.transfers.first { it.id == tid2 }
            assertEquals(TransferStatus.FAILED, failedTask2.status)
            assertEquals("mid-folder read permission denied", failedTask2.error)
            assertEquals("mid-folder read permission denied", controller.state.value.bannerMessage)

            // Part C: Host ControlMessage file_transfer_failed fails active transfer & sets banner
            controller.toggleRemoteSelect("/remote/bundle")
            controller.downloadSelectedRemoteToLocal()
            val tid3 = sentFs.last { it.type == FileTransferWire.FS_MSG_DOWNLOAD }.transferId!!
            controller.onControlFileTransferError("host disk full")
            val failedTask3 = controller.state.value.transfers.first { it.id == tid3 }
            assertEquals(TransferStatus.FAILED, failedTask3.status)
            assertEquals("host disk full", failedTask3.error)
            assertEquals("host disk full", controller.state.value.bannerMessage)
        } finally {
            controller.close()
        }
    }

    @Test
    fun livePermissionRevocationCancelsTransfersBlocksRemoteOpsAndRegrantAutoRefreshes() = runBlocking {
        val localDir = tempFolder.newFolder("perm_local")
        val f = File(localDir, "doc.txt").apply { writeText("hello") }
        val sentFs = CopyOnWriteArrayList<FsMessage>()
        val controller = newController(dlDir = localDir, sentFs = sentFs)
        try {
            controller.onFsChannelOpen()
            controller.onFilesChannelOpen()
            controller.handleFsRawMessage(
                FsMessage(
                    type = FileTransferWire.FS_MSG_HELLO,
                    ok = true,
                    platform = "linux",
                    separator = "/",
                    homeDir = "/home/u",
                    roots = listOf(FsRoot(id = "home", label = "Home", path = "/home/u", kind = "quick")),
                ).encode(),
            )
            val listReq = sentFs.last { it.type == FileTransferWire.FS_MSG_LIST }
            controller.handleFsRawMessage(
                FsMessage(
                    type = FileTransferWire.FS_MSG_LIST,
                    requestId = listReq.requestId,
                    path = "/home/u",
                    ok = true,
                    entries = listOf(FsEntry(name = "r.txt", path = "/home/u/r.txt", size = 12L)),
                ).encode(),
            )
            controller.toggleRemoteSelect("/home/u/r.txt")
            controller.downloadSelectedRemoteToLocal()
            val dlTid = controller.state.value.transfers.first().id
            controller.toggleRemoteSelect("/home/u/r.txt")
            controller.toggleLocalSelect(f.absolutePath)

            // Revoke permission live
            controller.onPermissionsChanged(false)
            assertFalse(controller.state.value.filePermissionGranted)
            assertTrue(controller.state.value.remotePane.selectedPaths.isEmpty())
            assertEquals(TransferStatus.CANCELED, controller.state.value.transfers.first { it.id == dlTid }.status)
            assertTrue(sentFs.any { it.type == FileTransferWire.FS_MSG_CANCEL_TRANSFER && it.transferId == dlTid })

            val countBeforeBlocked = sentFs.size
            controller.navigateRemote("/home/u/sub")
            controller.createRemoteDir("nope")
            controller.renameRemote("/home/u/r.txt", "renamed.txt")
            controller.toggleRemoteSelect("/home/u/r.txt")
            controller.deleteRemoteSelected()
            controller.downloadSelectedRemoteToLocal()
            controller.uploadSelectedLocalToRemote()
            assertEquals("all remote mutations & transfers must be blocked while revoked", countBeforeBlocked, sentFs.size)

            // Re-grant permission -> clears error and auto-refreshes remote pane
            controller.onPermissionsChanged(true)
            assertTrue(controller.state.value.filePermissionGranted)
            assertNull(controller.state.value.remotePane.error)
            assertNull(controller.state.value.bannerMessage)
            assertTrue(sentFs.size > countBeforeBlocked)
            assertEquals(FileTransferWire.FS_MSG_LIST, sentFs.last().type)
        } finally {
            controller.close()
        }
    }

    @Test
    fun emptyDirUploadAtPosixRootPreservesSlashDeduplicatesAncestorsAndIgnoresExpectedEexist() = runBlocking {
        val localDir = tempFolder.newFolder("posix_root_src")
        assertTrue(File(localDir, "pkg/shared/empty1").mkdirs())
        assertTrue(File(localDir, "pkg/shared/empty2").mkdirs())
        val sentFs = CopyOnWriteArrayList<FsMessage>()
        val controller = newController(dlDir = localDir, sentFs = sentFs)
        try {
            controller.onFsChannelOpen()
            controller.onFilesChannelOpen()
            controller.handleFsRawMessage(
                FsMessage(
                    type = FileTransferWire.FS_MSG_HELLO,
                    ok = true,
                    platform = "linux",
                    separator = "/",
                    homeDir = "/",
                    roots = listOf(FsRoot(id = "root", label = "/", path = "/", kind = "drive")),
                ).encode(),
            )
            val initReq = sentFs.last { it.type == FileTransferWire.FS_MSG_LIST }
            controller.handleFsRawMessage(
                FsMessage(
                    type = FileTransferWire.FS_MSG_LIST,
                    requestId = initReq.requestId,
                    path = "/",
                    ok = true,
                    entries = emptyList(),
                ).encode(),
            )
            waitUntil { controller.state.value.localPane.entries.any { it.name == "pkg" } }

            controller.toggleLocalSelect(File(localDir, "pkg").absolutePath)
            controller.uploadSelectedLocalToRemote()
            waitUntil { controller.state.value.transfers.any { it.status == TransferStatus.COMPLETED } }

            val mkdirs = sentFs.filter { it.type == FileTransferWire.FS_MSG_MKDIR }
            // Must be strictly 4 deduplicated mkdir calls in parent-before-child order, preserving POSIX "/"
            assertEquals(
                listOf("/" to "pkg", "/pkg" to "shared", "/pkg/shared" to "empty1", "/pkg/shared" to "empty2"),
                mkdirs.map { it.path to it.name },
            )

            // Expected "already exists" / "file exists" on internal batch mkdir must NOT show error banner
            val listCountBefore = sentFs.count { it.type == FileTransferWire.FS_MSG_LIST }
            controller.dismissBanner()
            controller.handleFsRawMessage(
                FsMessage(
                    type = FileTransferWire.FS_MSG_MKDIR,
                    requestId = mkdirs[0].requestId,
                    ok = false,
                    error = "mkdir /pkg: file exists",
                ).encode(),
            )
            assertNull("expected EEXIST on internal batch mkdir must not show banner", controller.state.value.bannerMessage)

            // Intermediate batch mkdir ok replies must NOT spam redundant FS_MSG_LIST refreshes
            controller.handleFsRawMessage(
                FsMessage(
                    type = FileTransferWire.FS_MSG_MKDIR,
                    requestId = mkdirs[1].requestId,
                    ok = true,
                ).encode(),
            )
            assertEquals(listCountBefore, sentFs.count { it.type == FileTransferWire.FS_MSG_LIST })
        } finally {
            controller.close()
        }
    }

    @Test
    fun safUploadUnknownSizeUpdatesTotalBytesBeforePass2AndEnforcesBatchCaps() = runBlocking {
        val localDir = tempFolder.newFolder("saf_src")
        val sentFs = CopyOnWriteArrayList<FsMessage>()
        val totalBytesSeenAtFirstChunk = AtomicLong(-1L)
        lateinit var controller: FileManagerController
        controller = FileManagerController(
            localFs = JvmLocalFsProvider(downloadDir = localDir),
            isClosed = { false },
            isFsOpen = { true },
            isFilesOpen = { true },
            sendFsRaw = { bytes -> sentFs.add(FsMessage.decode(bytes)); true },
            sendFilesBinary = { frame ->
                if (FileTransferCodec.decode(frame) is DecodedFileFrame.Chunk && totalBytesSeenAtFirstChunk.get() < 0L) {
                    totalBytesSeenAtFirstChunk.set(controller.state.value.transfers.firstOrNull()?.totalBytes ?: -1L)
                }
                true
            },
            filesBufferedAmount = { 0L },
            ioDispatcher = Dispatchers.IO,
            syncIncomingForTest = true,
        )
        try {
            controller.onFsChannelOpen()
            controller.onFilesChannelOpen()
            controller.handleFsRawMessage(
                FsMessage(type = FileTransferWire.FS_MSG_LIST, path = "/remote", ok = true, entries = emptyList()).encode(),
            )

            // Unknown SAF size (-1L) with actual 80 KiB stream
            val payload = ByteArray(80 * 1024) { (it % 251).toByte() }
            controller.uploadExternalFiles(
                listOf(
                    ExternalUploadSource(
                        name = "stream.bin",
                        size = -1L,
                        openStream = { ByteArrayInputStream(payload) },
                    ),
                ),
            )
            waitUntil { controller.state.value.transfers.any { it.status == TransferStatus.COMPLETED } }
            assertEquals(payload.size.toLong(), totalBytesSeenAtFirstChunk.get())
            assertEquals(payload.size.toLong(), controller.state.value.transfers.first().totalBytes)

            // Cap check: > MAX_FOLDER_TRANSFER_FILES rejected without enqueuing task
            controller.clearCompletedTransfers()
            controller.dismissBanner()
            val tooMany = (0..FileTransferWire.MAX_FOLDER_TRANSFER_FILES).map { i ->
                ExternalUploadSource(name = "f$i.txt", size = 1L, openStream = { ByteArrayInputStream(byteArrayOf(1)) })
            }
            controller.uploadExternalFiles(tooMany)
            assertTrue(controller.state.value.transfers.isEmpty())
            assertTrue(controller.state.value.bannerIsError)

            // Cap check: total declared bytes > MAX_FOLDER_TRANSFER_BYTES rejected without enqueuing task
            controller.dismissBanner()
            val hugeBatch = (0 until 5).map { i ->
                ExternalUploadSource(
                    name = "big$i.bin",
                    size = FileTransferWire.MAX_FILE_SIZE,
                    openStream = { ByteArrayInputStream(ByteArray(0)) },
                )
            }
            controller.uploadExternalFiles(hugeBatch)
            assertTrue(controller.state.value.transfers.isEmpty())
            assertTrue(controller.state.value.bannerIsError)
        } finally {
            controller.close()
        }
    }

    @Test
    fun localizedErrorResolverAndCanonicalProtectedPathsWork() = runBlocking {
        val protectedRoot = tempFolder.newFolder("protected_root")
        val sub = File(protectedRoot, "sub").apply { mkdirs() }
        val fs = JvmLocalFsProvider(downloadDir = protectedRoot)

        // Canonicalization blocks traversal forms pointing back at protected root
        val dotDotForm = File(sub, "..").path
        val dotForm = File(protectedRoot, ".").path
        val trailingSlashForm = protectedRoot.path + File.separator
        assertTrue(fs.renamePath(dotDotForm, "hijack").isFailure)
        assertTrue(fs.renamePath(dotForm, "hijack").isFailure)
        assertTrue(fs.deletePaths(listOf(dotDotForm)).isFailure)
        assertTrue(fs.deletePaths(listOf(trailingSlashForm)).isFailure)

        // Symlink pointing to protected root is also blocked after canonicalization (Unix/macOS)
        val linkDir = tempFolder.newFolder("link_holder")
        val symlink = File(linkDir, "alias_root")
        if (File.separatorChar == '/') {
            val createdLink = runCatching {
                Files.createSymbolicLink(symlink.toPath(), protectedRoot.toPath())
                true
            }.getOrDefault(false)
            if (createdLink) {
                assertTrue(fs.renamePath(symlink.absolutePath, "hijack").isFailure)
                assertTrue(fs.deletePaths(listOf(symlink.absolutePath)).isFailure)
            }
        }

        // Custom localized error resolver replaces raw English messages across controller + browser
        val sentFs = CopyOnWriteArrayList<FsMessage>()
        val controller = FileManagerController(
            localFs = fs,
            isClosed = { false },
            isFsOpen = { false },
            isFilesOpen = { false },
            sendFsRaw = { bytes -> sentFs.add(FsMessage.decode(bytes)); true },
            sendFilesBinary = { false },
            filesBufferedAmount = { 0L },
            ioDispatcher = Dispatchers.IO,
            resolveErrorText = { code, arg -> "LOC:${code.name}:${arg.orEmpty()}" },
            syncIncomingForTest = true,
        )
        try {
            controller.navigateRemote("/any")
            assertEquals("LOC:FS_CHANNEL_NOT_READY:", controller.state.value.remotePane.error)

            controller.onPermissionsChanged(false)
            assertEquals("LOC:PERMISSION_DISABLED:", controller.state.value.remotePane.error)

            controller.renameLocal(dotDotForm, "bad")
            waitUntil { controller.state.value.bannerMessage == "LOC:CANNOT_RENAME_PROTECTED:" }
        } finally {
            controller.close()
        }
    }

    @Test
    fun resumableWireModelsRoundTripAndOmitemptySafe() {
        val hello = FsMessage(
            type = FileTransferWire.FS_MSG_HELLO,
            ok = true,
            capabilities = listOf(
                FileTransferWire.FS_CAP_RESUME_V1,
                FileTransferWire.FS_CAP_STREAMING_SHA256,
                FileTransferWire.FS_CAP_LARGE_FILES,
            ),
        )
        val decHello = FsMessage.decode(hello.encode())
        assertEquals(hello.capabilities, decHello.capabilities)

        val legacyHello = FsMessage.decode("""{"type":"hello","ok":true}""".toByteArray(Charsets.UTF_8))
        assertNull(legacyHello.capabilities)

        val query = FsMessage(
            type = FileTransferWire.FS_MSG_RESUME_QUERY,
            requestId = "rq-1",
            transferId = "tx-1",
            name = "archive.iso",
            relPath = "iso/archive.iso",
            destDir = "/tmp/dest",
            fileSize = 5L * 1024L * 1024L * 1024L,
            fingerprint = "dp-fp-v1:0123456789abcdef",
            resumeKey = "abcdef0123456789abcdef0123456789",
        )
        val decQuery = FsMessage.decode(query.encode())
        assertEquals(query.fileSize, decQuery.fileSize)
        assertEquals(query.fingerprint, decQuery.fingerprint)
        assertEquals(query.resumeKey, decQuery.resumeKey)
        assertEquals(query.destDir, decQuery.destDir)
        assertEquals(query.relPath, decQuery.relPath)

        val ack = FsMessage(
            type = FileTransferWire.FS_MSG_RESUME_ACK,
            requestId = "rq-1",
            ok = true,
            resumeKey = query.resumeKey,
            resumeOffset = 4L * 1024L * 1024L,
            tailSha256 = "b".repeat(64),
        )
        val decAck = FsMessage.decode(ack.encode())
        assertEquals(ack.resumeOffset, decAck.resumeOffset)
        assertEquals(ack.tailSha256, decAck.tailSha256)

        val mFrame = FileTransferCodec.encodeManifest(
            FileManifest(
                id = "c".repeat(32),
                name = "video.mkv",
                size = 4L * 1024L * 1024L * 1024L,
                offset = 8L * 1024L * 1024L,
                resumeKey = query.resumeKey,
                fingerprint = query.fingerprint,
            ),
        )
        val decM = FileTransferCodec.decode(mFrame) as DecodedFileFrame.Manifest
        assertEquals("", decM.manifest.sha256)
        assertEquals(8L * 1024L * 1024L, decM.manifest.resolvedOffset)
        assertEquals(query.resumeKey, decM.manifest.resumeKey)
        assertEquals(query.fingerprint, decM.manifest.fingerprint)

        // Go omitempty manifest without sha256 or offset decodes safely
        val minimalManifestFrame = byteArrayOf(FileTransferWire.FRAME_MANIFEST) +
            """{"id":"${"c".repeat(32)}","name":"a.bin","size":1024}""".toByteArray(Charsets.UTF_8)
        val decMinM = FileTransferCodec.decode(minimalManifestFrame) as DecodedFileFrame.Manifest
        assertEquals("", decMinM.manifest.sha256)
        assertEquals(0L, decMinM.manifest.resolvedOffset)

        val cFrame = FileTransferCodec.encodeComplete(
            FileComplete(id = "c".repeat(32), sha256 = "1".repeat(64), rangeSha256 = "2".repeat(64)),
        )
        val decC = FileTransferCodec.decode(cFrame) as DecodedFileFrame.Complete
        assertEquals("1".repeat(64), decC.complete.sha256)
        assertEquals("2".repeat(64), decC.complete.rangeSha256)

        val legacyCFrame = byteArrayOf(FileTransferWire.FRAME_COMPLETE) +
            """{"id":"${"d".repeat(32)}"}""".toByteArray(Charsets.UTF_8)
        val decLegacyC = FileTransferCodec.decode(legacyCFrame) as DecodedFileFrame.Complete
        assertNull(decLegacyC.complete.sha256)
        assertNull(decLegacyC.complete.rangeSha256)
    }

    @Test
    fun resumableReceiverLargeFileDiskSpaceAndDisconnectResumeRoundTrip() {
        val dstDir = tempFolder.newFolder("rx_resume")
        val srcFile = File(tempFolder.newFolder("rx_src"), "archive.bin").apply {
            val data = ByteArray(256 * 1024) { idx -> ((idx * 31 + (idx shr 8) * 17) and 0xff).toByte() }
            writeBytes(data)
        }
        val payload = srcFile.readBytes()
        val fp = FileTransferResume.fastFingerprint(srcFile)

        // 1. >2 GiB manifest accepted when free space is sufficient, rejected when low.
        val space = AtomicLong(20L * 1024L * 1024L * 1024L)
        val capRx = FileTransferReceiver(baseDir = dstDir, freeSpaceProvider = { space.get() })
        try {
            val big3GiB = 3L * 1024L * 1024L * 1024L
            val m1 = FileTransferCodec.encodeManifest(
                FileManifest(id = "1".repeat(32), name = "m1.mkv", size = big3GiB, fingerprint = fp),
            )
            assertTrue(capRx.handle(m1).isSuccess)
            space.set(64L * 1024L * 1024L)
            val m2 = FileTransferCodec.encodeManifest(
                FileManifest(id = "2".repeat(32), name = "m2.mkv", size = 1024L, fingerprint = fp),
            )
            val lowErr = capRx.handle(m2).exceptionOrNull() as? FileReceiveException
            assertEquals(FileManagerErrorCode.INSUFFICIENT_DISK_SPACE, lowErr?.code)
        } finally {
            capRx.cancelAllActive()
        }

        // 2. Partial resumable receive -> flushPreserveResumable() -> probeResume -> resume with rangeSha256.
        val probe0 = FileTransferResume.probeResume(dstDir, "sub/archive.bin", "archive.bin", payload.size.toLong(), fp).getOrThrow()
        assertEquals(0L, probe0.resumeOffset)

        val rx1 = FileTransferReceiver(baseDir = dstDir)
        val id1 = "a".repeat(32)
        assertTrue(
            rx1.handle(
                FileTransferCodec.encodeManifest(
                    FileManifest(
                        id = id1,
                        name = "archive.bin",
                        size = payload.size.toLong(),
                        relPath = "sub/archive.bin",
                        resumeKey = probe0.resumeKey,
                        fingerprint = fp,
                    ),
                ),
            ).isSuccess,
        )
        val cut = 120 * 1024
        assertTrue(rx1.handle(FileTransferCodec.encodeChunk(id1, 0L, payload.copyOfRange(0, 60 * 1024))).isSuccess)
        assertTrue(rx1.handle(FileTransferCodec.encodeChunk(id1, 60L * 1024L, payload.copyOfRange(60 * 1024, cut))).isSuccess)
        rx1.flushPreserveResumable()

        val probe1 = FileTransferResume.probeResume(dstDir, "sub/archive.bin", "archive.bin", payload.size.toLong(), fp).getOrThrow()
        assertEquals(probe0.resumeKey, probe1.resumeKey)
        assertEquals(cut.toLong(), probe1.resumeOffset)
        assertEquals(FileTransferResume.tailSha256(srcFile, cut.toLong()), probe1.tailSha256)

        val rx2 = FileTransferReceiver(baseDir = dstDir)
        val id2 = "b".repeat(32)
        val startEv = rx2.handle(
            FileTransferCodec.encodeManifest(
                FileManifest(
                    id = id2,
                    name = "archive.bin",
                    size = payload.size.toLong(),
                    relPath = "sub/archive.bin",
                    offset = probe1.resumeOffset,
                    resumeKey = probe1.resumeKey,
                    fingerprint = fp,
                ),
            ),
        ).getOrThrow()
        assertEquals(cut.toLong(), startEv?.received)

        val remainder = payload.copyOfRange(cut, payload.size)
        var off = cut
        while (off < payload.size) {
            val end = minOf(off + FileTransferWire.CHUNK_SIZE, payload.size)
            assertTrue(rx2.handle(FileTransferCodec.encodeChunk(id2, off.toLong(), payload.copyOfRange(off, end))).isSuccess)
            off = end
        }
        val compEv = rx2.handle(
            FileTransferCodec.encodeComplete(FileComplete(id = id2, rangeSha256 = sha256Hex(remainder))),
        ).getOrThrow()
        assertEquals("complete", compEv?.type)
        assertTrue(File(compEv!!.path).readBytes().contentEquals(payload))
    }

    @Test
    fun controllerResumeQuerySecurityBoundaryAndResumeAllWork() = runBlocking {
        val approvedDir = tempFolder.newFolder("ctrl_approved")
        val evilDir = tempFolder.newFolder("ctrl_evil")
        val srcFile = File(approvedDir, "movie.bin").apply {
            writeBytes(ByteArray(150 * 1024) { idx -> (idx and 0xff).toByte() })
        }
        val fp = FileTransferResume.fastFingerprint(srcFile)
        val filesOpen = AtomicBoolean(true)
        val sentFs = CopyOnWriteArrayList<FsMessage>()
        val controller = FileManagerController(
            localFs = JvmLocalFsProvider(downloadDir = approvedDir),
            isClosed = { false },
            isFsOpen = { true },
            isFilesOpen = { filesOpen.get() },
            sendFsRaw = { bytes -> sentFs.add(FsMessage.decode(bytes)); true },
            sendFilesBinary = { filesOpen.get() },
            filesBufferedAmount = { 0L },
            ioDispatcher = Dispatchers.IO,
            syncIncomingForTest = true,
        )
        try {
            controller.onFsChannelOpen()
            controller.onFilesChannelOpen()
            controller.handleFsRawMessage(
                FsMessage(
                    type = FileTransferWire.FS_MSG_HELLO,
                    ok = true,
                    platform = "windows",
                    separator = "\\",
                    homeDir = "C:\\Users\\Dev",
                    downloadDir = "C:\\Users\\Dev\\Downloads",
                    capabilities = FileTransferWire.DEFAULT_FS_CAPABILITIES,
                ).encode(),
            )
            controller.handleFsRawMessage(
                FsMessage(
                    type = FileTransferWire.FS_MSG_LIST,
                    path = "C:\\Users\\Dev",
                    ok = true,
                    entries = listOf(FsEntry(name = "remote.bin", path = "C:\\Users\\Dev\\remote.bin", size = srcFile.length())),
                ).encode(),
            )

            // Unauthorized resume_query rejected.
            controller.handleFsRawMessage(
                FsMessage(
                    type = FileTransferWire.FS_MSG_RESUME_QUERY,
                    requestId = "rq-unauth",
                    transferId = "forged-tid",
                    name = "movie.bin",
                    destDir = evilDir.absolutePath,
                    fileSize = srcFile.length(),
                    fingerprint = fp,
                ).encode(),
            )
            val unauthAck = sentFs.last { it.type == FileTransferWire.FS_MSG_RESUME_ACK }
            assertFalse(unauthAck.isOk)

            // Start a download, then drop channel -> task becomes FAILED + resumable.
            controller.toggleRemoteSelect("C:\\Users\\Dev\\remote.bin")
            controller.downloadSelectedRemoteToLocal()
            val dlId = sentFs.last { it.type == FileTransferWire.FS_MSG_DOWNLOAD }.transferId!!
            filesOpen.set(false)
            controller.onFilesChannelClosed()
            assertEquals(1, controller.state.value.resumableTransferCount)
            assertTrue(controller.state.value.transfers.first { it.id == dlId }.canResume)

            // Reconnect -> resumeAllTransfers() re-issues download cleanly and is idempotent.
            filesOpen.set(true)
            controller.onFilesChannelOpen()
            assertEquals(1, controller.resumeAllTransfers())
            assertEquals(0, controller.resumeAllTransfers())
            assertEquals(TransferStatus.ACTIVE, controller.state.value.transfers.first { it.id == dlId }.status)
        } finally {
            controller.close()
        }
    }

    @Test
    fun externalSeekableContentSourceResumesFromOffsetAndTransientProbeErrorDoesNotTruncate() = runBlocking {
        val dlDir = tempFolder.newFolder("ext_seek_dl")
        val backingFile = File(tempFolder.newFolder("ext_seek_src"), "photo.heic").apply {
            writeBytes(ByteArray(180 * 1024) { idx -> ((idx * 17 + (idx shr 8) * 13) and 0xff).toByte() })
        }
        val payload = backingFile.readBytes()
        val expectedFp = FileTransferResume.fastFingerprint(backingFile)
        val resumeOffset = 120L * 1024L
        val expectedTail = FileTransferResume.tailSha256(backingFile, resumeOffset)
        val resumeKey = "abcdef0123456789abcdef0123456789"

        val sentFs = CopyOnWriteArrayList<FsMessage>()
        val sentFrames = CopyOnWriteArrayList<ByteArray>()
        val probeMode = AtomicReference("transient_error")
        lateinit var controller: FileManagerController
        controller = FileManagerController(
            localFs = JvmLocalFsProvider(downloadDir = dlDir),
            isClosed = { false },
            isFsOpen = { true },
            isFilesOpen = { true },
            sendFsRaw = { bytes ->
                val msg = FsMessage.decode(bytes)
                sentFs.add(msg)
                if (msg.type == FileTransferWire.FS_MSG_RESUME_QUERY) {
                    val ack = when (probeMode.get()) {
                        "transient_error" -> FsMessage(
                            type = FileTransferWire.FS_MSG_RESUME_ACK,
                            requestId = msg.requestId,
                            transferId = msg.transferId,
                            ok = false,
                            error = "too many concurrent file requests",
                            errorCode = "too_many_requests",
                        )
                        else -> FsMessage(
                            type = FileTransferWire.FS_MSG_RESUME_ACK,
                            requestId = msg.requestId,
                            transferId = msg.transferId,
                            ok = true,
                            resumeKey = resumeKey,
                            resumeOffset = resumeOffset,
                            tailSha256 = expectedTail,
                        )
                    }
                    controller.handleFsRawMessage(ack.encode())
                }
                true
            },
            sendFilesBinary = { frame -> sentFrames.add(frame); true },
            filesBufferedAmount = { 0L },
            ioDispatcher = Dispatchers.IO,
            syncIncomingForTest = true,
        )
        try {
            controller.onFsChannelOpen()
            controller.onFilesChannelOpen()
            controller.handleFsRawMessage(
                FsMessage(
                    type = FileTransferWire.FS_MSG_HELLO,
                    ok = true,
                    platform = "linux",
                    separator = "/",
                    homeDir = "/remote",
                    capabilities = FileTransferWire.DEFAULT_FS_CAPABILITIES,
                ).encode(),
            )
            controller.handleFsRawMessage(
                FsMessage(type = FileTransferWire.FS_MSG_LIST, path = "/remote", ok = true, entries = emptyList()).encode(),
            )

            val contentSource = ExternalUploadSource(
                name = "photo.heic",
                size = payload.size.toLong(),
                openStream = { ByteArrayInputStream(payload) },
                openSeekableChannel = {
                    val raf = RandomAccessFile(backingFile, "r")
                    CloseableFileChannel(raf.channel) { runCatching { raf.close() } }
                },
            )

            // 1. Transient too_many_requests ack must fail recoverably without sending an Offset=0 Manifest (O_TRUNC).
            controller.uploadExternalFiles(listOf(contentSource))
            waitUntil { controller.state.value.transfers.firstOrNull()?.status == TransferStatus.FAILED }
            val failedTask = controller.state.value.transfers.first()
            assertTrue("transient probe failure must remain resumable", failedTask.canResume)
            assertTrue("must not send Manifest at offset 0 on transient probe failure", sentFrames.isEmpty())
            val rq = sentFs.last { it.type == FileTransferWire.FS_MSG_RESUME_QUERY }
            assertEquals(expectedFp, rq.fingerprint)

            // 2. Resume after transient error -> resumes at 120 KiB and sends range_sha256 for remaining 60 KiB.
            probeMode.set("resume_ok")
            assertTrue(controller.resumeTransfer(failedTask.id))
            waitUntil { controller.state.value.transfers.firstOrNull()?.status == TransferStatus.COMPLETED }

            val decoded = sentFrames.map { FileTransferCodec.decode(it) }
            val manifest = decoded.filterIsInstance<DecodedFileFrame.Manifest>().single().manifest
            assertEquals(resumeOffset, manifest.resolvedOffset)
            assertEquals(resumeKey, manifest.resumeKey)
            assertEquals(expectedFp, manifest.fingerprint)
            val firstChunk = decoded.filterIsInstance<DecodedFileFrame.Chunk>().first()
            assertEquals(resumeOffset, firstChunk.offset)
            val complete = decoded.filterIsInstance<DecodedFileFrame.Complete>().single().complete
            assertNull(complete.sha256)
            assertEquals(sha256Hex(payload.copyOfRange(resumeOffset.toInt(), payload.size)), complete.rangeSha256)
        } finally {
            controller.close()
        }
    }

    @Test
    fun receiverZeroFreeSpaceActiveKeyConflictDanglingSymlinkAndMultiFileDownloadResume() = runBlocking {
        val dstDir = tempFolder.newFolder("rx_hardening")
        val payload = ByteArray(128 * 1024) { idx -> (idx and 0xff).toByte() }
        val srcFile = File(tempFolder.newFolder("rx_hardening_src"), "clip.bin").apply { writeBytes(payload) }
        val fp = FileTransferResume.fastFingerprint(srcFile)

        // 1. Free space == 0L must reject with INSUFFICIENT_DISK_SPACE (never bypass as Long.MAX_VALUE).
        val zeroSpaceRx = FileTransferReceiver(baseDir = dstDir, freeSpaceProvider = { 0L })
        val zeroErr = zeroSpaceRx.handle(
            FileTransferCodec.encodeManifest(
                FileManifest(id = "1".repeat(32), name = "clip.bin", size = 1024L, fingerprint = fp),
            ),
        ).exceptionOrNull() as? FileReceiveException
        assertEquals(FileManagerErrorCode.INSUFFICIENT_DISK_SPACE, zeroErr?.code)

        // 2. Synchronized receiver.probeResume rejects active resume key with RESUME_CONFLICT.
        val rx = FileTransferReceiver(baseDir = dstDir)
        try {
            val probe0 = rx.probeResume(dstDir, "nested/clip.bin", "clip.bin", payload.size.toLong(), fp).getOrThrow()
            assertTrue(
                rx.handle(
                    FileTransferCodec.encodeManifest(
                        FileManifest(
                            id = "2".repeat(32),
                            name = "clip.bin",
                            size = payload.size.toLong(),
                            relPath = "nested/clip.bin",
                            resumeKey = probe0.resumeKey,
                            fingerprint = fp,
                        ),
                    ),
                ).isSuccess,
            )
            val conflictErr = rx.probeResume(dstDir, "nested/clip.bin", "clip.bin", payload.size.toLong(), fp)
                .exceptionOrNull() as? FileManagerException
            assertEquals(FileManagerErrorCode.RESUME_CONFLICT, conflictErr?.code)

            // Recursive sweep cleans expired nested partials while keeping active ones intact.
            val nestedDir = File(dstDir, "nested")
            val staleKey = "9".repeat(32)
            val stalePart = FileTransferResume.partFile(nestedDir, staleKey).apply {
                writeBytes(byteArrayOf(1, 2, 3))
                setLastModified(1_000L)
            }
            val staleMeta = FileTransferResume.metaFile(nestedDir, staleKey)
            FileTransferResume.writeMetaAtomic(
                staleMeta,
                ResumeMeta(
                    resumeKey = staleKey,
                    name = "old.bin",
                    size = 100L,
                    fingerprint = fp,
                    received = 3L,
                    updatedAt = 1L,
                ),
            )
            staleMeta.setLastModified(1_000L)
            val swept = rx.sweepStaleResumes(dstDir)
            assertEquals(1, swept)
            assertFalse(stalePart.exists())
            assertTrue(FileTransferResume.partFile(nestedDir, probe0.resumeKey).exists())
        } finally {
            rx.cancelAllActive()
        }

        // 3. Dangling symlink on .part must be rejected even though File.exists() returns false.
        if (File.separatorChar == '/') {
            val linkKey = "7".repeat(32)
            val partLink = FileTransferResume.partFile(dstDir, linkKey)
            val created = runCatching {
                Files.createSymbolicLink(partLink.toPath(), File(dstDir, "does-not-exist-target").toPath())
                true
            }.getOrDefault(false)
            if (created) {
                assertFalse("dangling symlink has exists() == false", partLink.exists())
                assertTrue("isSymlink detects dangling symlink", FileTransferResume.isSymlink(partLink))
                val symRx = FileTransferReceiver(baseDir = dstDir)
                val symErr = symRx.handle(
                    FileTransferCodec.encodeManifest(
                        FileManifest(
                            id = "3".repeat(32),
                            name = "sym.bin",
                            size = 100L,
                            resumeKey = linkKey,
                        ),
                    ),
                ).exceptionOrNull() as? FileReceiveException
                assertEquals(FileManagerErrorCode.INVALID_PATH, symErr?.code)
            }
        }

        // 4. Multi-file download resume sends skip_rel_paths and avoids double-counting out-of-order download_ack.
        val sentFs = CopyOnWriteArrayList<FsMessage>()
        val filesOpen = AtomicBoolean(true)
        val controller = FileManagerController(
            localFs = JvmLocalFsProvider(downloadDir = dstDir),
            isClosed = { false },
            isFsOpen = { true },
            isFilesOpen = { filesOpen.get() },
            sendFsRaw = { bytes -> sentFs.add(FsMessage.decode(bytes)); true },
            sendFilesBinary = { true },
            filesBufferedAmount = { 0L },
            ioDispatcher = Dispatchers.IO,
            syncIncomingForTest = true,
        )
        try {
            controller.onFsChannelOpen()
            controller.onFilesChannelOpen()
            controller.handleFsRawMessage(
                FsMessage(
                    type = FileTransferWire.FS_MSG_LIST,
                    path = "/remote",
                    ok = true,
                    entries = listOf(FsEntry(name = "bundle", path = "/remote/bundle", isDir = true)),
                ).encode(),
            )
            controller.toggleRemoteSelect("/remote/bundle")
            controller.downloadSelectedRemoteToLocal()
            val dlId = sentFs.last { it.type == FileTransferWire.FS_MSG_DOWNLOAD }.transferId!!

            // File 1 completes, then channel disconnects.
            val f1Data = "file-one-bytes".toByteArray(Charsets.UTF_8)
            val f1Id = "4".repeat(32)
            controller.handleFilesBinaryFrame(
                FileTransferCodec.encodeManifest(
                    FileManifest(
                        id = f1Id,
                        name = "one.bin",
                        size = f1Data.size.toLong(),
                        sha256 = sha256Hex(f1Data),
                        relPath = "bundle/one.bin",
                        transferId = dlId,
                    ),
                ),
            )
            controller.handleFilesBinaryFrame(FileTransferCodec.encodeChunk(f1Id, 0L, f1Data))
            controller.handleFilesBinaryFrame(FileTransferCodec.encodeComplete(FileComplete(id = f1Id)))

            filesOpen.set(false)
            controller.onFilesChannelClosed()
            assertTrue(controller.state.value.transfers.first { it.id == dlId }.canResume)

            // Reconnect and resume -> FS_MSG_DOWNLOAD includes skip_rel_paths=["bundle/one.bin"].
            filesOpen.set(true)
            controller.onFilesChannelOpen()
            assertTrue(controller.resumeTransfer(dlId))
            val resumedReq = sentFs.last { it.type == FileTransferWire.FS_MSG_DOWNLOAD }
            assertEquals(listOf("bundle/one.bin"), resumedReq.skipRelPaths)

            // File 2 completes on DataChannelFiles BEFORE resumed download_ack arrives on DataChannelFS!
            val f2Data = "file-two-bytes-longer".toByteArray(Charsets.UTF_8)
            val f2Id = "5".repeat(32)
            controller.handleFilesBinaryFrame(
                FileTransferCodec.encodeManifest(
                    FileManifest(
                        id = f2Id,
                        name = "two.bin",
                        size = f2Data.size.toLong(),
                        sha256 = sha256Hex(f2Data),
                        relPath = "bundle/two.bin",
                        transferId = dlId,
                    ),
                ),
            )
            controller.handleFilesBinaryFrame(FileTransferCodec.encodeChunk(f2Id, 0L, f2Data))
            controller.handleFilesBinaryFrame(FileTransferCodec.encodeComplete(FileComplete(id = f2Id)))

            // Late download_ack reporting the 1 remaining file must complete cleanly without double-counting.
            controller.handleFsRawMessage(
                FsMessage(
                    type = FileTransferWire.FS_MSG_DOWNLOAD_ACK,
                    transferId = dlId,
                    ok = true,
                    fileCount = 1,
                    totalBytes = f2Data.size.toLong(),
                ).encode(),
            )
            val doneTask = controller.state.value.transfers.first { it.id == dlId }
            assertEquals(TransferStatus.COMPLETED, doneTask.status)
            assertEquals(2, doneTask.fileCount)
            assertEquals(2, doneTask.completedFiles)
            assertEquals((f1Data.size + f2Data.size).toLong(), doneTask.totalBytes)
        } finally {
            controller.close()
        }
    }

    private fun newController(
        dlDir: File,
        sentFs: CopyOnWriteArrayList<FsMessage>,
        sentFiles: CopyOnWriteArrayList<ByteArray> = CopyOnWriteArrayList(),
        syncIncomingForTest: Boolean = true,
    ): FileManagerController = FileManagerController(
        localFs = JvmLocalFsProvider(downloadDir = dlDir),
        isClosed = { false },
        isFsOpen = { true },
        isFilesOpen = { true },
        sendFsRaw = { bytes -> sentFs.add(FsMessage.decode(bytes)); true },
        sendFilesBinary = { bytes -> sentFiles.add(bytes); true },
        filesBufferedAmount = { 0L },
        ioDispatcher = Dispatchers.IO,
        syncIncomingForTest = syncIncomingForTest,
    )

    private suspend fun waitUntil(timeoutMs: Long = 3_000L, predicate: () -> Boolean) {
        val deadline = System.currentTimeMillis() + timeoutMs
        while (System.currentTimeMillis() < deadline) {
            if (predicate()) return
            delay(15L)
        }
        assertTrue("condition timed out after ${timeoutMs}ms", predicate())
    }

    private fun sha256Hex(data: ByteArray): String =
        MessageDigest.getInstance("SHA-256").digest(data).joinToString("") { "%02x".format(it.toInt() and 0xff) }
}
