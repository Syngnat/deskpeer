package top.syngnat.deskpeer.core.net

import top.syngnat.deskpeer.core.model.Device
import top.syngnat.deskpeer.core.model.WakeDeviceResponse

data class WakeOutcomeEvaluation(
    val isError: Boolean,
    val succeededVia: String = "",
    val failedDetail: String = "",
    val offlineGateways: List<String> = emptyList(),
    val noRelaysTried: Boolean = false,
    val wirelessMacWarning: Boolean = false,
)

object WakeOutcomePolicy {
    fun evaluate(resp: WakeDeviceResponse, device: Device): WakeOutcomeEvaluation {
        val succeededNames = mutableListOf<String>()
        val failedDetails = mutableListOf<String>()
        var gatewaySucceeded = false
        var gatewayFailed = false

        for (r in resp.results) {
            val name = r.relayDeviceName.trim().ifBlank { r.relayDeviceId.take(8) }.ifBlank { "relay" }
            val isGateway = r.relayRole.trim().equals("wol_relay", ignoreCase = true)
            if (r.ok) {
                succeededNames += name
                if (isGateway) gatewaySucceeded = true
            } else {
                if (isGateway) gatewayFailed = true
                val err = r.error.trim().ifBlank { "timeout" }
                failedDetails += "$name: $err"
            }
        }

        val offlineGws = resp.offlineGateways.map { it.trim() }.filter { it.isNotEmpty() }
        val wirelessWarn = resp.targetMacWired == false || (resp.targetMacWired == null && device.isSelectedMacWireless)

        return when {
            resp.relaysSucceeded > 0 && !(gatewayFailed && !gatewaySucceeded) -> {
                val via = succeededNames.joinToString(", ").ifBlank { resp.relaysSucceeded.toString() }
                WakeOutcomeEvaluation(
                    isError = false,
                    succeededVia = via,
                    failedDetail = failedDetails.joinToString("; "),
                    offlineGateways = if (gatewaySucceeded) emptyList() else offlineGws,
                    wirelessMacWarning = wirelessWarn,
                )
            }
            gatewayFailed && !gatewaySucceeded -> {
                WakeOutcomeEvaluation(
                    isError = true,
                    succeededVia = succeededNames.joinToString(", "),
                    failedDetail = failedDetails.joinToString("; ").ifBlank { "timeout" },
                    offlineGateways = offlineGws,
                    wirelessMacWarning = wirelessWarn,
                )
            }
            resp.relaysTried == 0 -> {
                WakeOutcomeEvaluation(
                    isError = offlineGws.isNotEmpty(),
                    offlineGateways = offlineGws,
                    noRelaysTried = true,
                    wirelessMacWarning = wirelessWarn,
                )
            }
            else -> {
                WakeOutcomeEvaluation(
                    isError = true,
                    failedDetail = failedDetails.joinToString("; ").ifBlank {
                        resp.results.firstOrNull { it.error.isNotBlank() }?.error ?: "timeout"
                    },
                    offlineGateways = offlineGws,
                    wirelessMacWarning = wirelessWarn,
                )
            }
        }
    }
}
