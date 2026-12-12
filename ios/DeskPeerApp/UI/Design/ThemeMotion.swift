import SwiftUI

/// Motion values shared by the design layer. They mirror the generated motion
/// tokens without importing any N4 types; components degrade to a short fade
/// when Reduce Motion is enabled.
enum DeskPeerMotion {
    static let feedbackTime: Double = 0.12
    static let selectionTime: Double = 0.18
    static let modalTime: Double = 0.18
    static let reducedTime: Double = 0.09

    static func feedback(reduced: Bool) -> Animation {
        .easeOut(duration: reduced ? reducedTime : feedbackTime)
    }

    static func selection(reduced: Bool) -> Animation {
        .easeOut(duration: reduced ? reducedTime : selectionTime)
    }

    static func modal(reduced: Bool) -> Animation {
        .easeOut(duration: reduced ? reducedTime : modalTime)
    }

    static func spring(_ spring: DeskPeerPressSpring) -> Animation {
        .interpolatingSpring(stiffness: spring.stiffness, damping: spring.damping)
    }
}
