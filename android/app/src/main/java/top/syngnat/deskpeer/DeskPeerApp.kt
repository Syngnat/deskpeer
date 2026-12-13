package top.syngnat.deskpeer

import android.app.Application
import android.content.Context
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import top.syngnat.deskpeer.core.i18n.AppLanguage
import top.syngnat.deskpeer.core.net.ApiClient
import top.syngnat.deskpeer.core.net.NatProbe
import top.syngnat.deskpeer.core.security.IdentityManager
import top.syngnat.deskpeer.core.security.SecureStore
import top.syngnat.deskpeer.core.update.UpdateManager

class AppContainer(context: Application) {
    val secureStore = SecureStore(context)
    val api = ApiClient(secureStore)
    val identity = IdentityManager(secureStore)
    val update = UpdateManager(context, secureStore.loadUpdateProxy(), secureStore.loadUpdateSourceMode())
}

class DeskPeerApp : Application() {
    lateinit var container: AppContainer
        private set

    private val networkLock = Any()
    private var lastNetworkHandle: Long? = null
    private var lastTransportMask: Int = -1

    override fun attachBaseContext(base: Context) {
        super.attachBaseContext(AppLanguage.wrapSaved(base, SecureStore.savedLanguageTag(base)))
    }

    override fun onCreate() {
        super.onCreate()
        container = AppContainer(this)
        registerNetworkChangeObserver()
    }

    private fun registerNetworkChangeObserver() {
        runCatching {
            val cm = getSystemService(ConnectivityManager::class.java) ?: return
            cm.registerDefaultNetworkCallback(
                object : ConnectivityManager.NetworkCallback() {
                    override fun onAvailable(network: Network) {
                        val handle = network.networkHandle
                        var changed = false
                        synchronized(networkLock) {
                            val prev = lastNetworkHandle
                            lastNetworkHandle = handle
                            if (prev != null && prev != handle) {
                                lastTransportMask = -1
                                changed = true
                            }
                        }
                        if (changed) {
                            NatProbe.onNetworkChanged()
                        }
                    }

                    override fun onLost(network: Network) {
                        val handle = network.networkHandle
                        var changed = false
                        synchronized(networkLock) {
                            if (lastNetworkHandle == handle) {
                                lastNetworkHandle = null
                                lastTransportMask = -1
                                changed = true
                            }
                        }
                        if (changed) {
                            NatProbe.onNetworkChanged()
                        }
                    }

                    override fun onCapabilitiesChanged(network: Network, networkCapabilities: NetworkCapabilities) {
                        val mask = transportMask(networkCapabilities)
                        var changed = false
                        synchronized(networkLock) {
                            val prev = lastTransportMask
                            lastTransportMask = mask
                            if (prev != -1 && prev != mask) {
                                changed = true
                            }
                        }
                        if (changed) {
                            NatProbe.onNetworkChanged()
                        }
                    }
                },
            )
        }
    }

    private fun transportMask(capabilities: NetworkCapabilities): Int {
        var mask = 0
        if (capabilities.hasTransport(NetworkCapabilities.TRANSPORT_WIFI)) mask = mask or 1
        if (capabilities.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR)) mask = mask or 2
        if (capabilities.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET)) mask = mask or 4
        if (capabilities.hasTransport(NetworkCapabilities.TRANSPORT_VPN)) mask = mask or 8
        return mask
    }
}
