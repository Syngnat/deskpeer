package top.syngnat.deskpeer.core.session

import org.junit.Assert.assertEquals
import org.junit.Test

class MediaPickerSupportTest {

    @Test
    fun clampMediaPickLimitRespectsSystemLimitAndMinimum() {
        assertEquals(100, MediaPickerSupport.clampMediaPickLimit(requested = 100, systemMaxLimit = null))
        assertEquals(100, MediaPickerSupport.clampMediaPickLimit(requested = 100, systemMaxLimit = 500))
        assertEquals(50, MediaPickerSupport.clampMediaPickLimit(requested = 100, systemMaxLimit = 50))
        assertEquals(2, MediaPickerSupport.clampMediaPickLimit(requested = 1, systemMaxLimit = 50))
        assertEquals(100, MediaPickerSupport.clampMediaPickLimit(requested = 100, systemMaxLimit = 1))
    }

    @Test
    fun ensureExtensionForMimeAddsKnownMediaExtensionsOnlyWhenMissing() {
        assertEquals("1000012345.jpg", MediaPickerSupport.ensureExtensionForMime("1000012345", "image/jpeg"))
        assertEquals("clip.mp4", MediaPickerSupport.ensureExtensionForMime("clip", "video/mp4"))
        assertEquals("live.heic", MediaPickerSupport.ensureExtensionForMime("live", "image/heic; charset=binary"))
        assertEquals("IMG_001.PNG", MediaPickerSupport.ensureExtensionForMime("IMG_001.PNG", "image/jpeg"))
        assertEquals("unknown_item", MediaPickerSupport.ensureExtensionForMime("unknown_item", null))
    }

    @Test
    fun deduplicateBatchFileNameAvoidsCaseInsensitiveCollisionsAndTraversal() {
        val used = mutableSetOf<String>()
        assertEquals("IMG_001.jpg", MediaPickerSupport.deduplicateBatchFileName("IMG_001.jpg", used))
        assertEquals("img_001_2.JPG", MediaPickerSupport.deduplicateBatchFileName("img_001.JPG", used))
        assertEquals("IMG_001_3.jpg", MediaPickerSupport.deduplicateBatchFileName("IMG_001.jpg", used))
        assertEquals("note", MediaPickerSupport.deduplicateBatchFileName("note", used))
        assertEquals("NOTE_2", MediaPickerSupport.deduplicateBatchFileName("NOTE", used))
        assertEquals("file_6", MediaPickerSupport.deduplicateBatchFileName("../escape.jpg", used))
    }
}
