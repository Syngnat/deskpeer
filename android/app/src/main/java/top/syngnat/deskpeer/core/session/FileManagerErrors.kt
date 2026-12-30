package top.syngnat.deskpeer.core.session

import android.content.Context
import top.syngnat.deskpeer.R
import java.io.IOException

enum class FileManagerErrorCode {
    DIR_UNAVAILABLE,
    PERMISSION_DENIED,
    PERMISSION_DISABLED,
    FS_CHANNEL_NOT_READY,
    FILES_CHANNEL_NOT_READY,
    SELECT_FOLDER_FIRST,
    SELECT_REMOTE_FOLDER_FIRST,
    INVALID_FILE_NAME,
    INVALID_PATH,
    ALREADY_EXISTS,
    CREATE_FOLDER_FAILED,
    CANNOT_RENAME_PROTECTED,
    RENAME_FAILED,
    CANNOT_DELETE_PROTECTED,
    DELETE_FAILED,
    NO_ITEMS_SELECTED,
    FILE_NOT_FOUND,
    FILE_TOO_LARGE,
    BATCH_TOO_MANY_FILES,
    BATCH_TOO_LARGE,
    NO_TRANSFERABLE_FILES,
    READ_FILE_FAILED,
    UPLOAD_PREPARE_FAILED,
    UPLOAD_FAILED,
    FILE_SIZE_CHANGED,
    RECEIVE_FAILED,
    CHUNK_OUT_OF_ORDER,
    FILE_INCOMPLETE,
    CHECKSUM_MISMATCH,
    SAVE_FAILED,
    INSUFFICIENT_DISK_SPACE,
    RESUME_CONFLICT,
    REMOTE_LIST_FAILED,
    REMOTE_OP_FAILED,
    REMOTE_DOWNLOAD_FAILED,
    CLIPBOARD_FILES_DISABLED,
    ;

    fun defaultEnglishMessage(arg: String? = null): String {
        val cleanArg = arg?.trim().orEmpty()
        return when (this) {
            DIR_UNAVAILABLE -> "Directory is unavailable"
            PERMISSION_DENIED -> "Permission denied"
            PERMISSION_DISABLED -> "File transfer is disabled on the remote computer."
            FS_CHANNEL_NOT_READY -> "File browser channel is not ready"
            FILES_CHANNEL_NOT_READY -> "File transfer channel is not ready"
            SELECT_FOLDER_FIRST -> "Select a folder first"
            SELECT_REMOTE_FOLDER_FIRST -> "Select a remote folder first"
            INVALID_FILE_NAME -> "Invalid file or folder name"
            INVALID_PATH -> "Invalid file path"
            ALREADY_EXISTS -> "A file or folder with that name already exists"
            CREATE_FOLDER_FAILED -> "Failed to create folder"
            CANNOT_RENAME_PROTECTED -> "Cannot rename this protected path"
            RENAME_FAILED -> "Failed to rename item"
            CANNOT_DELETE_PROTECTED -> "Cannot delete this protected path"
            DELETE_FAILED -> if (cleanArg.isNotEmpty()) "Failed to delete $cleanArg" else "Failed to delete selected items"
            NO_ITEMS_SELECTED -> "No items selected"
            FILE_NOT_FOUND -> if (cleanArg.isNotEmpty()) "File not found: $cleanArg" else "File not found"
            FILE_TOO_LARGE -> if (cleanArg.isNotEmpty()) "$cleanArg exceeds the 64 GiB file size limit" else "File exceeds the 64 GiB size limit"
            BATCH_TOO_MANY_FILES -> "Too many files in transfer batch (limit 2,000)"
            BATCH_TOO_LARGE -> "Transfer batch exceeds the 256 GiB limit"
            NO_TRANSFERABLE_FILES -> "No transferable files found"
            READ_FILE_FAILED -> if (cleanArg.isNotEmpty()) "Unable to read file: $cleanArg" else "Unable to read selected file"
            UPLOAD_PREPARE_FAILED -> "Failed to prepare files for upload"
            UPLOAD_FAILED -> "File upload failed"
            FILE_SIZE_CHANGED -> "File size changed during transfer"
            RECEIVE_FAILED -> "File receive failed"
            CHUNK_OUT_OF_ORDER -> "Incoming file data arrived out of order"
            FILE_INCOMPLETE -> "Received file is incomplete"
            CHECKSUM_MISMATCH -> "File verification failed (checksum mismatch)"
            SAVE_FAILED -> "Failed to save received file"
            INSUFFICIENT_DISK_SPACE -> "Insufficient storage space for file transfer"
            RESUME_CONFLICT -> "Another transfer for this file is already active"
            REMOTE_LIST_FAILED -> "Failed to list remote directory"
            REMOTE_OP_FAILED -> "Remote file operation failed"
            REMOTE_DOWNLOAD_FAILED -> "Remote file download failed"
            CLIPBOARD_FILES_DISABLED -> "Clipboard file transfers are disabled"
        }
    }
}

class FileManagerException(
    val code: FileManagerErrorCode,
    val arg: String? = null,
    message: String = code.defaultEnglishMessage(arg),
    cause: Throwable? = null,
) : IOException(message, cause)

class FileReceiveException(
    val code: FileManagerErrorCode,
    val transferId: String? = null,
    val arg: String? = null,
    message: String = code.defaultEnglishMessage(arg),
    cause: Throwable? = null,
) : IOException(message, cause)

internal fun classifyFileManagerError(err: Throwable, fallback: FileManagerErrorCode): Pair<FileManagerErrorCode, String?> {
    when (err) {
        is FileManagerException -> return err.code to err.arg
        is FileReceiveException -> return err.code to err.arg
    }
    val lower = err.message?.trim()?.lowercase().orEmpty()
    return when {
        "invalid file name" in lower || "file name is too long" in lower || "reserved file name" in lower ->
            FileManagerErrorCode.INVALID_FILE_NAME to null
        "relative file path" in lower || "relative path" in lower || "escapes target" in lower ->
            FileManagerErrorCode.INVALID_PATH to null
        else -> fallback to null
    }
}

internal fun fileManagerErrorStringRes(code: FileManagerErrorCode, hasArg: Boolean = false): Int = when (code) {
    FileManagerErrorCode.DIR_UNAVAILABLE -> R.string.files_error_dir_unavailable
    FileManagerErrorCode.PERMISSION_DENIED -> R.string.files_error_permission_denied
    FileManagerErrorCode.PERMISSION_DISABLED -> R.string.files_permission_disabled
    FileManagerErrorCode.FS_CHANNEL_NOT_READY -> R.string.files_error_fs_channel_not_ready
    FileManagerErrorCode.FILES_CHANNEL_NOT_READY -> R.string.files_error_files_channel_not_ready
    FileManagerErrorCode.SELECT_FOLDER_FIRST -> R.string.files_error_select_folder_first
    FileManagerErrorCode.SELECT_REMOTE_FOLDER_FIRST -> R.string.files_error_select_remote_folder_first
    FileManagerErrorCode.INVALID_FILE_NAME -> R.string.files_error_invalid_file_name
    FileManagerErrorCode.INVALID_PATH -> R.string.files_error_invalid_path
    FileManagerErrorCode.ALREADY_EXISTS -> R.string.files_error_already_exists
    FileManagerErrorCode.CREATE_FOLDER_FAILED -> R.string.files_error_create_folder_failed
    FileManagerErrorCode.CANNOT_RENAME_PROTECTED -> R.string.files_error_cannot_rename_protected
    FileManagerErrorCode.RENAME_FAILED -> R.string.files_error_rename_failed
    FileManagerErrorCode.CANNOT_DELETE_PROTECTED -> R.string.files_error_cannot_delete_protected
    FileManagerErrorCode.DELETE_FAILED ->
        if (hasArg) R.string.files_error_delete_failed_item else R.string.files_error_delete_failed
    FileManagerErrorCode.NO_ITEMS_SELECTED -> R.string.files_error_no_items_selected
    FileManagerErrorCode.FILE_NOT_FOUND ->
        if (hasArg) R.string.files_error_file_not_found_item else R.string.files_error_file_not_found
    FileManagerErrorCode.FILE_TOO_LARGE ->
        if (hasArg) R.string.files_error_file_too_large_item else R.string.files_error_file_too_large
    FileManagerErrorCode.BATCH_TOO_MANY_FILES -> R.string.files_error_batch_too_many_files
    FileManagerErrorCode.BATCH_TOO_LARGE -> R.string.files_error_batch_too_large
    FileManagerErrorCode.NO_TRANSFERABLE_FILES -> R.string.files_error_no_transferable_files
    FileManagerErrorCode.READ_FILE_FAILED ->
        if (hasArg) R.string.files_error_read_file_failed_item else R.string.files_error_read_file_failed
    FileManagerErrorCode.UPLOAD_PREPARE_FAILED -> R.string.files_error_upload_prepare_failed
    FileManagerErrorCode.UPLOAD_FAILED -> R.string.files_error_upload_failed
    FileManagerErrorCode.FILE_SIZE_CHANGED -> R.string.files_error_file_size_changed
    FileManagerErrorCode.RECEIVE_FAILED -> R.string.files_error_receive_failed
    FileManagerErrorCode.CHUNK_OUT_OF_ORDER -> R.string.files_error_chunk_out_of_order
    FileManagerErrorCode.FILE_INCOMPLETE -> R.string.files_error_file_incomplete
    FileManagerErrorCode.CHECKSUM_MISMATCH -> R.string.files_error_checksum_mismatch
    FileManagerErrorCode.SAVE_FAILED -> R.string.files_error_save_failed
    FileManagerErrorCode.INSUFFICIENT_DISK_SPACE -> R.string.files_error_insufficient_disk_space
    FileManagerErrorCode.RESUME_CONFLICT -> R.string.files_error_resume_conflict
    FileManagerErrorCode.REMOTE_LIST_FAILED -> R.string.files_error_remote_list_failed
    FileManagerErrorCode.REMOTE_OP_FAILED -> R.string.files_error_remote_op_failed
    FileManagerErrorCode.REMOTE_DOWNLOAD_FAILED -> R.string.files_error_remote_download_failed
    FileManagerErrorCode.CLIPBOARD_FILES_DISABLED -> R.string.files_error_clipboard_disabled
}

internal fun resolveFileManagerError(
    context: Context,
    code: FileManagerErrorCode,
    arg: String? = null,
): String {
    val cleanArg = arg?.trim().orEmpty()
    val hasArg = cleanArg.isNotEmpty()
    val resId = fileManagerErrorStringRes(code, hasArg)
    return if (hasArg && code in FORMAT_ARG_CODES) {
        context.getString(resId, cleanArg)
    } else {
        context.getString(resId)
    }
}

private val FORMAT_ARG_CODES = setOf(
    FileManagerErrorCode.DELETE_FAILED,
    FileManagerErrorCode.FILE_NOT_FOUND,
    FileManagerErrorCode.FILE_TOO_LARGE,
    FileManagerErrorCode.READ_FILE_FAILED,
)
