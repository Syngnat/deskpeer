package top.syngnat.deskpeer.ui.components

import androidx.compose.runtime.Composable
import androidx.compose.ui.res.stringResource
import top.syngnat.deskpeer.R
import top.syngnat.deskpeer.core.session.HostCodecRecommendation
import top.syngnat.deskpeer.core.session.VideoCodec

/**
 * Shared localized guidance for switching from CPU software video encoding/decoding
 * to hardware HEVC across N4 and legacy session quality drawers.
 */
@Composable
fun codecRecommendationMessage(recommendation: HostCodecRecommendation): String = when {
    recommendation.activeCodec == VideoCodec.AV1 &&
        recommendation.hostUsesSoftwareEncoding &&
        recommendation.localUsesSoftwareDecode ->
        stringResource(R.string.quality_codec_recommend_av1_both_soft)
    recommendation.activeCodec == VideoCodec.AV1 && recommendation.hostUsesSoftwareEncoding ->
        stringResource(R.string.quality_codec_recommend_av1_host_soft)
    recommendation.activeCodec == VideoCodec.AV1 ->
        stringResource(R.string.quality_codec_recommend_av1_local_soft)
    else ->
        stringResource(R.string.quality_codec_recommend_host_soft, recommendation.activeCodec.hudLabel)
}
