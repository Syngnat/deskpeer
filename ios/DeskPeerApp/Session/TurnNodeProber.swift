import DeskPeerCore
import Foundation
import Network

/// Concurrently probes configured TURN relay nodes using a lightweight RFC 5389
/// UDP STUN Binding Request with a TCP handshake fallback, bounded to ~0.9s per node.
enum TurnNodeProber {
    static let defaultTimeoutSeconds: TimeInterval = 0.9
    private static let stunMagicCookieBytes: [UInt8] = [0x21, 0x12, 0xA4, 0x42]

    private static func makeSerialProbeQueue(kind: String) -> DispatchQueue {
        DispatchQueue(label: "top.syngnat.deskpeer.turn-prober.\(kind)", qos: .userInitiated)
    }

    static func probeNodes(
        _ nodes: [TurnNodeInfo],
        timeoutSeconds: TimeInterval = defaultTimeoutSeconds
    ) async -> [TurnNodeProbeResult] {
        guard !nodes.isEmpty else { return [] }
        let boundedTimeout = max(timeoutSeconds, 0.15)
        var ordered = [TurnNodeProbeResult?](repeating: nil, count: nodes.count)
        await withTaskGroup(of: (Int, TurnNodeProbeResult).self) { group in
            for (idx, node) in nodes.enumerated() {
                group.addTask {
                    let result = await probeNode(node, timeoutSeconds: boundedTimeout)
                    return (idx, result)
                }
            }
            for await (idx, result) in group {
                ordered[idx] = result
            }
        }
        return ordered.enumerated().map { idx, result in
            if let result { return result }
            let node = nodes[idx]
            return TurnNodeProbeResult(
                host: TurnNodeSelector.normalizeHost(node.host),
                label: cleanLabel(node.label),
                reachable: false
            )
        }
    }

    static func probeNode(
        _ node: TurnNodeInfo,
        timeoutSeconds: TimeInterval = defaultTimeoutSeconds
    ) async -> TurnNodeProbeResult {
        let host = TurnNodeSelector.normalizeHost(node.host)
        let label = cleanLabel(node.label)
        let endpoints = TurnNodeSelector.probeEndpoints(for: node)
        guard endpoints.udp != nil || endpoints.tcp != nil else {
            return TurnNodeProbeResult(host: host, label: label, reachable: false)
        }

        let boundedTotal = max(timeoutSeconds, 0.15)
        let deadlineNs = DispatchTime.now().uptimeNanoseconds + UInt64(boundedTotal * 1_000_000_000.0)

        if let (udpHost, udpPort) = endpoints.udp, !Task.isCancelled {
            let remaining = remainingSeconds(until: deadlineNs)
            let udpBudget = endpoints.tcp != nil
                ? min(remaining, max(0.45, boundedTotal * 0.65))
                : remaining
            if udpBudget > 0.05,
               let rttMs = await probeUDPSTUN(host: udpHost, port: udpPort, timeoutSeconds: udpBudget) {
                return TurnNodeProbeResult(
                    host: host,
                    label: label,
                    reachable: true,
                    rttMs: rttMs,
                    transport: "udp"
                )
            }
        }

        if let (tcpHost, tcpPort) = endpoints.tcp, !Task.isCancelled {
            let remaining = remainingSeconds(until: deadlineNs)
            if remaining > 0.05,
               let rttMs = await probeTCPHandshake(host: tcpHost, port: tcpPort, timeoutSeconds: remaining) {
                return TurnNodeProbeResult(
                    host: host,
                    label: label,
                    reachable: true,
                    rttMs: rttMs,
                    transport: "tcp"
                )
            }
        }

        return TurnNodeProbeResult(host: host, label: label, reachable: false)
    }

    private static func probeUDPSTUN(host: String, port: UInt16, timeoutSeconds: TimeInterval) async -> Int? {
        guard let nwPort = NWEndpoint.Port(rawValue: port) else { return nil }
        let session = ProbeConnectionSession(queue: makeSerialProbeQueue(kind: "udp"))
        return await withTaskCancellationHandler {
            await withCheckedContinuation { cont in
                session.startUDPSTUN(host: host, port: nwPort, timeoutSeconds: timeoutSeconds, continuation: cont)
            }
        } onCancel: {
            session.cancel()
        }
    }

    private static func probeTCPHandshake(host: String, port: UInt16, timeoutSeconds: TimeInterval) async -> Int? {
        guard let nwPort = NWEndpoint.Port(rawValue: port) else { return nil }
        let session = ProbeConnectionSession(queue: makeSerialProbeQueue(kind: "tcp"))
        return await withTaskCancellationHandler {
            await withCheckedContinuation { cont in
                session.startTCPHandshake(host: host, port: nwPort, timeoutSeconds: timeoutSeconds, continuation: cont)
            }
        } onCancel: {
            session.cancel()
        }
    }

    private static func cleanLabel(_ raw: String?) -> String? {
        let trimmed = raw?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        return trimmed.isEmpty ? nil : trimmed
    }

    private static func remainingSeconds(until deadlineNs: UInt64) -> TimeInterval {
        let now = DispatchTime.now().uptimeNanoseconds
        guard deadlineNs > now else { return 0 }
        return Double(deadlineNs - now) / 1_000_000_000.0
    }

    fileprivate static func isMatchingSTUNResponse(_ data: Data, expectedTxId: [UInt8]) -> Bool {
        guard data.count >= 20, expectedTxId.count == 12 else { return false }
        let bytes = [UInt8](data)
        for i in 0..<4 where bytes[4 + i] != stunMagicCookieBytes[i] {
            return false
        }
        for i in 0..<12 where bytes[8 + i] != expectedTxId[i] {
            return false
        }
        return true
    }
}

private final class ProbeConnectionSession: @unchecked Sendable {
    private let queue: DispatchQueue
    private let lock = NSLock()
    private var connection: NWConnection?
    private var timeoutWork: DispatchWorkItem?
    private var continuation: CheckedContinuation<Int?, Never>?
    private var finished = false
    private var requestSent = false
    private var startedAtNs: UInt64 = 0

    init(queue: DispatchQueue) {
        self.queue = queue
    }

    func startUDPSTUN(
        host: String,
        port: NWEndpoint.Port,
        timeoutSeconds: TimeInterval,
        continuation: CheckedContinuation<Int?, Never>
    ) {
        let (reqPacket, txId) = NatProbe.buildBindingRequest()
        let reqData = Data(reqPacket)
        let conn = NWConnection(host: NWEndpoint.Host(host), port: port, using: .udp)

        guard install(connection: conn, timeoutSeconds: timeoutSeconds, continuation: continuation) else {
            return
        }

        conn.stateUpdateHandler = { [weak self] state in
            guard let self else { return }
            switch state {
            case .ready:
                let shouldSend: Bool = self.lock.withLock {
                    if self.finished || self.requestSent { return false }
                    self.requestSent = true
                    self.startedAtNs = DispatchTime.now().uptimeNanoseconds
                    return true
                }
                guard shouldSend else { return }
                self.receiveMatchingUDP(conn: conn, expectedTxId: txId)
                conn.send(content: reqData, completion: .contentProcessed { [weak self] error in
                    if error != nil {
                        self?.finish(nil)
                    }
                })
            case .failed:
                self.finish(nil)
            case .waiting(let err):
                if Self.isImmediateFailure(err) {
                    self.finish(nil)
                }
            case .cancelled:
                self.finish(nil)
            default:
                break
            }
        }
        conn.start(queue: queue)
    }

    func startTCPHandshake(
        host: String,
        port: NWEndpoint.Port,
        timeoutSeconds: TimeInterval,
        continuation: CheckedContinuation<Int?, Never>
    ) {
        let conn = NWConnection(host: NWEndpoint.Host(host), port: port, using: .tcp)
        lock.withLock {
            startedAtNs = DispatchTime.now().uptimeNanoseconds
        }
        guard install(connection: conn, timeoutSeconds: timeoutSeconds, continuation: continuation) else {
            return
        }

        conn.stateUpdateHandler = { [weak self] state in
            guard let self else { return }
            switch state {
            case .ready:
                let startNs = self.lock.withLock { self.startedAtNs }
                let nowNs = DispatchTime.now().uptimeNanoseconds
                let rttMs = nowNs > startNs ? max(1, Int((nowNs - startNs) / 1_000_000)) : 1
                self.finish(rttMs)
            case .failed:
                self.finish(nil)
            case .waiting(let err):
                if Self.isImmediateFailure(err) {
                    self.finish(nil)
                }
            case .cancelled:
                self.finish(nil)
            default:
                break
            }
        }
        conn.start(queue: queue)
    }

    func cancel() {
        finish(nil)
    }

    private func install(
        connection conn: NWConnection,
        timeoutSeconds: TimeInterval,
        continuation: CheckedContinuation<Int?, Never>
    ) -> Bool {
        let timer = DispatchWorkItem { [weak self] in
            self?.finish(nil)
        }
        let installed: Bool = lock.withLock {
            if finished {
                return false
            }
            self.connection = conn
            self.continuation = continuation
            self.timeoutWork = timer
            return true
        }
        if !installed {
            timer.cancel()
            conn.cancel()
            continuation.resume(returning: nil)
            return false
        }
        queue.asyncAfter(deadline: .now() + timeoutSeconds, execute: timer)
        return true
    }

    private func receiveMatchingUDP(conn: NWConnection, expectedTxId: [UInt8]) {
        conn.receiveMessage { [weak self] content, _, _, error in
            guard let self else { return }
            if let data = content, TurnNodeProber.isMatchingSTUNResponse(data, expectedTxId: expectedTxId) {
                let startNs = self.lock.withLock { self.startedAtNs }
                let nowNs = DispatchTime.now().uptimeNanoseconds
                let rttMs = nowNs > startNs ? max(1, Int((nowNs - startNs) / 1_000_000)) : 1
                self.finish(rttMs)
                return
            }
            if error != nil {
                self.finish(nil)
                return
            }
            let stillActive = self.lock.withLock { !self.finished }
            if stillActive {
                self.receiveMatchingUDP(conn: conn, expectedTxId: expectedTxId)
            }
        }
    }

    private func finish(_ result: Int?) {
        let (cont, conn, timer): (CheckedContinuation<Int?, Never>?, NWConnection?, DispatchWorkItem?) = lock.withLock {
            if finished {
                return (nil, nil, nil)
            }
            finished = true
            let c = continuation
            continuation = nil
            let nw = connection
            connection = nil
            let t = timeoutWork
            timeoutWork = nil
            return (c, nw, t)
        }
        timer?.cancel()
        if let conn {
            queue.async {
                conn.stateUpdateHandler = nil
                conn.cancel()
            }
        }
        cont?.resume(returning: result)
    }

    private static func isImmediateFailure(_ error: NWError) -> Bool {
        if case .posix(let code) = error {
            return code == .ECONNREFUSED || code == .ENETUNREACH || code == .EHOSTUNREACH || code == .EACCES
        }
        return false
    }
}
