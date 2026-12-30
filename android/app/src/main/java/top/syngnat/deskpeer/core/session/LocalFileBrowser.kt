package top.syngnat.deskpeer.core.session

import android.content.Context
import android.net.Uri
import android.os.Environment
import android.provider.OpenableColumns
import top.syngnat.deskpeer.core.model.FileTransferPaths
import top.syngnat.deskpeer.core.model.FileTransferWire
import top.syngnat.deskpeer.core.model.FsEntry
import top.syngnat.deskpeer.core.model.FsRoot
import java.io.Closeable
import java.io.File
import java.io.FileInputStream
import java.io.IOException
import java.io.InputStream
import java.nio.channels.FileChannel
import java.nio.file.Files
import java.util.Locale

class CloseableFileChannel(
    val channel: FileChannel,
    private val closeAction: () -> Unit,
) : Closeable {
    override fun close() {
        runCatching { channel.close() }
        runCatching { closeAction() }
    }
}

data class LocalListResult(
    val resolvedPath: String,
    val parentPath: String,
    val entries: List<FsEntry>,
    val error: String? = null,
    val errorCode: FileManagerErrorCode? = null,
)

data class LocalTransferItem(
    val relPath: String,
    val size: Long,
    val isDir: Boolean = false,
    val localPath: String = "",
    val openStream: (() -> InputStream)? = null,
    val openSeekableChannel: (() -> CloseableFileChannel?)? = null,
)

data class ExternalUploadSource(
    val name: String,
    val size: Long,
    val openStream: () -> InputStream,
    val openSeekableChannel: (() -> CloseableFileChannel?)? = null,
)

interface LocalFsProvider {
    fun defaultDownloadDir(): File
    fun listRoots(): List<FsRoot>
    fun hasSharedStorageAccess(): Boolean
    fun listDir(path: String): LocalListResult
    fun makeDir(parentPath: String, name: String): Result<FsEntry>
    fun renamePath(path: String, newName: String): Result<String>
    fun deletePaths(paths: List<String>): Result<Unit>
    fun collectUploadItems(paths: List<String>): Result<Pair<List<LocalTransferItem>, Long>>
    fun createEmptySubDirs(baseDir: File, relPaths: List<String>): Result<Unit>
}

open class JvmLocalFsProvider(
    private val downloadDir: File,
    private val extraRoots: () -> List<FsRoot> = { emptyList() },
    private val sharedAccessCheck: () -> Boolean = { true },
) : LocalFsProvider {

    override fun defaultDownloadDir(): File {
        if (!downloadDir.exists()) downloadDir.mkdirs()
        return downloadDir
    }

    override fun hasSharedStorageAccess(): Boolean = sharedAccessCheck()

    override fun listRoots(): List<FsRoot> {
        val roots = mutableListOf(
            FsRoot(id = "all_disks", label = "All", path = "", kind = "all"),
        )
        val seen = LinkedHashSet<String>().apply { add("") }
        fun addRoot(root: FsRoot) {
            val clean = runCatching { File(root.path).canonicalPath }.getOrDefault(root.path)
            if (clean.isEmpty() || !seen.add(clean)) return
            val dir = File(root.path)
            if (dir.isDirectory && dir.listFiles() != null) {
                roots.add(root.copy(path = dir.absolutePath))
            }
        }
        extraRoots().forEach(::addRoot)
        val dl = defaultDownloadDir()
        addRoot(FsRoot(id = "deskpeer_downloads", label = "DeskPeer", path = dl.absolutePath, kind = "quick"))
        return roots
    }

    override fun listDir(path: String): LocalListResult {
        val trimmed = path.trim()
        if (trimmed.isEmpty()) {
            val entries = listRoots()
                .filter { it.path.isNotEmpty() }
                .map { root ->
                    val f = File(root.path)
                    FsEntry(
                        name = root.label,
                        path = root.path,
                        isDir = true,
                        size = root.totalBytes,
                        modTime = (f.lastModified() / 1000L).coerceAtLeast(0L),
                    )
                }
            return LocalListResult(resolvedPath = "", parentPath = "", entries = entries)
        }
        val dir = File(trimmed)
        if (!dir.exists() || !dir.isDirectory) {
            return LocalListResult(
                resolvedPath = dir.absolutePath,
                parentPath = parentFor(dir),
                entries = emptyList(),
                error = FileManagerErrorCode.DIR_UNAVAILABLE.defaultEnglishMessage(),
                errorCode = FileManagerErrorCode.DIR_UNAVAILABLE,
            )
        }
        val children = dir.listFiles()
            ?: return LocalListResult(
                resolvedPath = dir.absolutePath,
                parentPath = parentFor(dir),
                entries = emptyList(),
                error = FileManagerErrorCode.PERMISSION_DENIED.defaultEnglishMessage(),
                errorCode = FileManagerErrorCode.PERMISSION_DENIED,
            )
        val entries = children
            .filterNot { FileTransferResume.isTemporaryTransferArtifact(it.name) }
            .map { child ->
            val isDir = child.isDirectory
            FsEntry(
                name = child.name,
                path = child.absolutePath,
                isDir = isDir,
                size = if (isDir) 0L else child.length().coerceAtLeast(0L),
                modTime = (child.lastModified() / 1000L).coerceAtLeast(0L),
                hidden = child.name.startsWith("."),
                readOnly = !child.canWrite(),
            )
        }.sortedWith(
            compareByDescending<FsEntry> { it.isDir }
                .thenBy { it.name.lowercase(Locale.US) }
                .thenBy { it.name },
        )
        return LocalListResult(
            resolvedPath = dir.absolutePath,
            parentPath = parentFor(dir),
            entries = entries,
        )
    }

    override fun makeDir(parentPath: String, name: String): Result<FsEntry> {
        val trimmedParent = parentPath.trim()
        if (trimmedParent.isEmpty()) return Result.failure(FileManagerException(FileManagerErrorCode.SELECT_FOLDER_FIRST))
        val safe = runCatching { FileTransferPaths.safeName(name) }
            .getOrElse { return Result.failure(FileManagerException(FileManagerErrorCode.INVALID_FILE_NAME, cause = it)) }
        val target = File(trimmedParent, safe)
        if (target.exists()) return Result.failure(FileManagerException(FileManagerErrorCode.ALREADY_EXISTS))
        if (!target.mkdir()) return Result.failure(FileManagerException(FileManagerErrorCode.CREATE_FOLDER_FAILED))
        return Result.success(
            FsEntry(
                name = safe,
                path = target.absolutePath,
                isDir = true,
                modTime = (target.lastModified() / 1000L).coerceAtLeast(0L),
            ),
        )
    }

    override fun renamePath(path: String, newName: String): Result<String> {
        val trimmed = path.trim()
        val protected = protectedPaths()
        if (isProtectedTarget(trimmed, protected)) {
            return Result.failure(FileManagerException(FileManagerErrorCode.CANNOT_RENAME_PROTECTED))
        }
        val safe = runCatching { FileTransferPaths.safeName(newName) }
            .getOrElse { return Result.failure(FileManagerException(FileManagerErrorCode.INVALID_FILE_NAME, cause = it)) }
        val src = File(trimmed)
        val parent = src.parentFile ?: return Result.failure(FileManagerException(FileManagerErrorCode.CANNOT_RENAME_PROTECTED))
        val dst = File(parent, safe)
        if (src.absolutePath == dst.absolutePath) return Result.success(dst.absolutePath)
        if (dst.exists()) return Result.failure(FileManagerException(FileManagerErrorCode.ALREADY_EXISTS))
        if (!src.renameTo(dst)) return Result.failure(FileManagerException(FileManagerErrorCode.RENAME_FAILED))
        return Result.success(dst.absolutePath)
    }

    override fun deletePaths(paths: List<String>): Result<Unit> {
        if (paths.isEmpty()) return Result.failure(FileManagerException(FileManagerErrorCode.NO_ITEMS_SELECTED))
        val protected = protectedPaths()
        for (raw in paths) {
            val trimmed = raw.trim()
            if (isProtectedTarget(trimmed, protected)) {
                return Result.failure(FileManagerException(FileManagerErrorCode.CANNOT_DELETE_PROTECTED))
            }
            val target = File(trimmed)
            if (target.exists() && !target.deleteRecursively()) {
                return Result.failure(FileManagerException(FileManagerErrorCode.DELETE_FAILED, arg = target.name))
            }
        }
        return Result.success(Unit)
    }

    override fun collectUploadItems(paths: List<String>): Result<Pair<List<LocalTransferItem>, Long>> {
        if (paths.isEmpty()) return Result.failure(FileManagerException(FileManagerErrorCode.NO_ITEMS_SELECTED))
        val items = mutableListOf<LocalTransferItem>()
        var totalBytes = 0L

        for (raw in paths) {
            val file = File(raw.trim())
            if (!file.exists()) return Result.failure(FileManagerException(FileManagerErrorCode.FILE_NOT_FOUND, arg = file.name))
            val baseName = runCatching { FileTransferPaths.safeName(file.name) }
                .getOrElse { return Result.failure(FileManagerException(FileManagerErrorCode.INVALID_FILE_NAME, cause = it)) }
            if (file.isFile) {
                val len = file.length()
                if (len > FileTransferWire.MAX_FILE_SIZE) {
                    return Result.failure(FileManagerException(FileManagerErrorCode.FILE_TOO_LARGE, arg = baseName))
                }
                totalBytes += len
                if (items.size + 1 > FileTransferWire.MAX_FOLDER_TRANSFER_FILES) {
                    return Result.failure(FileManagerException(FileManagerErrorCode.BATCH_TOO_MANY_FILES))
                }
                if (totalBytes > FileTransferWire.MAX_FOLDER_TRANSFER_BYTES) {
                    return Result.failure(FileManagerException(FileManagerErrorCode.BATCH_TOO_LARGE))
                }
                items.add(
                    LocalTransferItem(
                        relPath = baseName,
                        size = len,
                        isDir = false,
                        localPath = file.absolutePath,
                        openStream = { FileInputStream(file) },
                    ),
                )
                continue
            }
            if (!file.isDirectory) continue
            var foundAny = false
            val stack = ArrayDeque<Pair<File, String>>()
            stack.add(file to baseName)
            while (stack.isNotEmpty()) {
                val (dir, relPrefix) = stack.removeFirst()
                val children = dir.listFiles()?.sortedBy { it.name.lowercase(Locale.US) } ?: continue
                if (children.isEmpty()) {
                    foundAny = true
                    items.add(LocalTransferItem(relPath = relPrefix, size = 0L, isDir = true, localPath = dir.absolutePath))
                    continue
                }
                for (child in children) {
                    if (isSymlink(child) || FileTransferResume.isTemporaryTransferArtifact(child.name)) continue
                    val childRel = runCatching {
                        FileTransferPaths.safeRelPath("$relPrefix/${child.name}")
                    }.getOrNull() ?: continue
                    if (child.isDirectory) {
                        stack.add(child to childRel)
                    } else if (child.isFile) {
                        val len = child.length()
                        if (len > FileTransferWire.MAX_FILE_SIZE) {
                            return Result.failure(FileManagerException(FileManagerErrorCode.FILE_TOO_LARGE, arg = childRel))
                        }
                        totalBytes += len
                        if (items.size + 1 > FileTransferWire.MAX_FOLDER_TRANSFER_FILES) {
                            return Result.failure(FileManagerException(FileManagerErrorCode.BATCH_TOO_MANY_FILES))
                        }
                        if (totalBytes > FileTransferWire.MAX_FOLDER_TRANSFER_BYTES) {
                            return Result.failure(FileManagerException(FileManagerErrorCode.BATCH_TOO_LARGE))
                        }
                        foundAny = true
                        items.add(
                            LocalTransferItem(
                                relPath = childRel,
                                size = len,
                                isDir = false,
                                localPath = child.absolutePath,
                                openStream = { FileInputStream(child) },
                            ),
                        )
                    }
                }
            }
            if (!foundAny) {
                items.add(LocalTransferItem(relPath = baseName, size = 0L, isDir = true, localPath = file.absolutePath))
            }
        }
        if (items.isEmpty()) {
            return Result.failure(FileManagerException(FileManagerErrorCode.NO_TRANSFERABLE_FILES))
        }
        return Result.success(items to totalBytes)
    }

    override fun createEmptySubDirs(baseDir: File, relPaths: List<String>): Result<Unit> {
        val rootCanon = runCatching {
            if (!baseDir.exists()) baseDir.mkdirs()
            baseDir.canonicalFile
        }.getOrElse { return Result.failure(FileManagerException(FileManagerErrorCode.CREATE_FOLDER_FAILED, cause = it)) }
        for (raw in relPaths) {
            val clean = runCatching { FileTransferPaths.safeRelPath(raw) }
                .getOrElse { return Result.failure(FileManagerException(FileManagerErrorCode.INVALID_PATH, cause = it)) }
            var target = baseDir
            for (seg in clean.split('/')) {
                target = File(target, seg)
            }
            val targetCanon = target.canonicalFile
            if (targetCanon != rootCanon && !targetCanon.path.startsWith(rootCanon.path + File.separator)) {
                return Result.failure(FileManagerException(FileManagerErrorCode.INVALID_PATH))
            }
            if (!target.exists() && !target.mkdirs()) {
                return Result.failure(FileManagerException(FileManagerErrorCode.CREATE_FOLDER_FAILED))
            }
        }
        return Result.success(Unit)
    }

    protected open fun protectedPaths(): Set<String> {
        val set = LinkedHashSet<String>()
        fun addWithCanonical(raw: String) {
            val trimmed = raw.trim()
            if (trimmed.isEmpty()) return
            set.add(trimmed)
            val f = File(trimmed)
            set.add(f.absolutePath)
            runCatching { f.canonicalPath }.getOrNull()?.let { set.add(it) }
        }
        addWithCanonical(defaultDownloadDir().absolutePath)
        listRoots().forEach { if (it.path.isNotEmpty()) addWithCanonical(it.path) }
        return set
    }

    private fun isProtectedTarget(rawPath: String, protected: Set<String>): Boolean {
        val trimmed = rawPath.trim()
        if (trimmed.isEmpty()) return true
        if (FileTransferPaths.isProtectedRootPath(trimmed, protected)) return true
        val target = File(trimmed)
        val normalized = runCatching { target.toPath().normalize().toString() }.getOrDefault(target.absolutePath)
        if (FileTransferPaths.isProtectedRootPath(normalized, protected)) return true
        val canonical = runCatching { target.canonicalPath }.getOrDefault(target.absolutePath)
        return FileTransferPaths.isProtectedRootPath(canonical, protected)
    }

    private fun parentFor(dir: File): String {
        val parent = dir.parentFile ?: return ""
        val parentPath = parent.absolutePath
        if (parentPath == dir.absolutePath) return ""
        return if (parent.listFiles() != null) parentPath else ""
    }

    private fun isSymlink(file: File): Boolean = runCatching {
        Files.isSymbolicLink(file.toPath())
    }.getOrDefault(false)
}

class AndroidLocalFsProvider(
    context: Context,
) : JvmLocalFsProvider(
    downloadDir = resolveAndroidDownloadDir(context),
    extraRoots = { buildAndroidRoots(context) },
    sharedAccessCheck = {
        runCatching {
            val ext = Environment.getExternalStorageDirectory()
            ext != null && ext.isDirectory && ext.listFiles() != null
        }.getOrDefault(false)
    },
) {
    companion object {
        fun resolveAndroidDownloadDir(context: Context): File {
            val publicDl = runCatching {
                @Suppress("DEPRECATION")
                Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_DOWNLOADS)
            }.getOrNull()
            if (publicDl != null && publicDl.isDirectory && publicDl.canWrite()) {
                val deskpeerPublic = File(publicDl, "DeskPeer")
                if (deskpeerPublic.exists() || deskpeerPublic.mkdirs()) {
                    if (deskpeerPublic.canWrite()) return deskpeerPublic
                }
            }
            val appExternal = context.getExternalFilesDir(Environment.DIRECTORY_DOWNLOADS) ?: context.filesDir
            val fallback = File(appExternal, "DeskPeer")
            if (!fallback.exists()) fallback.mkdirs()
            return fallback
        }

        private fun buildAndroidRoots(context: Context): List<FsRoot> {
            val out = mutableListOf<FsRoot>()
            val appDl = resolveAndroidDownloadDir(context)
            val ext = runCatching { Environment.getExternalStorageDirectory() }.getOrNull()
            if (ext != null && ext.isDirectory && ext.listFiles() != null) {
                out.add(
                    FsRoot(
                        id = "internal",
                        label = "Internal",
                        path = ext.absolutePath,
                        kind = "drive",
                        totalBytes = ext.totalSpace,
                        freeBytes = ext.freeSpace,
                    ),
                )
            }
            @Suppress("DEPRECATION")
            val candidates = listOf(
                Triple("downloads", "Downloads", Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_DOWNLOADS)),
                Triple("dcim", "DCIM", Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_DCIM)),
                Triple("documents", "Documents", Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_DOCUMENTS)),
                Triple("pictures", "Pictures", Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_PICTURES)),
            )
            for ((id, label, dir) in candidates) {
                if (dir != null && dir.isDirectory && dir.listFiles() != null) {
                    out.add(FsRoot(id = id, label = label, path = dir.absolutePath, kind = "quick"))
                }
            }
            out.add(FsRoot(id = "deskpeer_downloads", label = "DeskPeer", path = appDl.absolutePath, kind = "quick"))
            return out
        }

        fun resolveExternalSources(context: Context, uris: List<Uri>): List<ExternalUploadSource> {
            val resolver = context.contentResolver
            val usedLowerNames = mutableSetOf<String>()
            return uris.mapNotNull { uri ->
                var displayName = ""
                var size = -1L
                runCatching {
                    resolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE), null, null, null)?.use { cursor ->
                        if (cursor.moveToFirst()) {
                            val nameIdx = cursor.getColumnIndex(OpenableColumns.DISPLAY_NAME)
                            if (nameIdx >= 0) displayName = cursor.getString(nameIdx).orEmpty()
                            val sizeIdx = cursor.getColumnIndex(OpenableColumns.SIZE)
                            if (sizeIdx >= 0 && !cursor.isNull(sizeIdx)) size = cursor.getLong(sizeIdx)
                        }
                    }
                }
                val resolvedSize = MediaPickerSupport.queryAssetSizeFallback(resolver, uri, size)
                val mimeType = runCatching { resolver.getType(uri) }.getOrNull()
                val fallbackName = uri.lastPathSegment?.substringAfterLast('/')?.ifBlank { "file" } ?: "file"
                val namedWithExt = MediaPickerSupport.ensureExtensionForMime(
                    name = displayName.ifBlank { fallbackName },
                    mimeType = mimeType,
                )
                val safeName = MediaPickerSupport.deduplicateBatchFileName(
                    candidate = namedWithExt,
                    usedLowerNames = usedLowerNames,
                )
                ExternalUploadSource(
                    name = safeName,
                    size = resolvedSize,
                    openStream = {
                        resolver.openInputStream(uri)
                            ?: throw FileManagerException(FileManagerErrorCode.READ_FILE_FAILED, arg = safeName)
                    },
                    openSeekableChannel = {
                        val pfd = runCatching { resolver.openFileDescriptor(uri, "r") }.getOrNull()
                        if (pfd == null) {
                            null
                        } else {
                            var fis: FileInputStream? = null
                            try {
                                val stream = FileInputStream(pfd.fileDescriptor)
                                fis = stream
                                val ch = stream.channel
                                // Verify random-access seekability; pipe-backed or virtual providers fail
                                // position(0) or report inconsistent size and fall back smoothly to openStream.
                                ch.position(0L)
                                val chSize = ch.size()
                                if (chSize < 0L || (resolvedSize > 0L && chSize == 0L)) {
                                    runCatching { stream.close() }
                                    runCatching { pfd.close() }
                                    null
                                } else {
                                    CloseableFileChannel(ch) {
                                        runCatching { stream.close() }
                                        runCatching { pfd.close() }
                                    }
                                }
                            } catch (_: Throwable) {
                                runCatching { fis?.close() }
                                runCatching { pfd.close() }
                                null
                            }
                        }
                    },
                )
            }
        }
    }
}
