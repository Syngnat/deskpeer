import DeskPeerCore
import SwiftUI

struct N4FileManagerQueueBar: View {
    @Environment(\.n4Palette) private var n4
    let queue: FileTransferQueueState
    let canResume: Bool
    let onToggleExpanded: () -> Void
    let onClearCompleted: () -> Void
    let onCancelJob: (String) -> Void
    let onResumeJob: (String) -> Void
    let onResumeAll: () -> Void

    var body: some View {
        VStack(spacing: 0) {
            Rectangle().fill(n4.stageBorder).frame(height: 1)

            headerStrip

            if queue.expanded {
                Rectangle().fill(n4.stageBorder).frame(height: 1)
                if queue.jobs.isEmpty {
                    Text(L10n.t("暂无传输任务，勾选文件后点击上传或下载即可开始。"))
                        .font(.system(size: N4TokensGen.textXs))
                        .foregroundStyle(n4.stageMuted)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(.horizontal, N4TokensGen.spaceS3)
                        .padding(.vertical, N4TokensGen.spaceS3)
                } else {
                    ScrollView {
                        LazyVStack(spacing: N4TokensGen.spaceS2) {
                            ForEach(queue.jobs) { job in
                                jobRow(job)
                            }
                        }
                        .padding(.horizontal, N4TokensGen.spaceS3)
                        .padding(.vertical, N4TokensGen.spaceS2)
                    }
                    .frame(maxHeight: 176)
                }
            }
        }
        .background(n4.stageSurface)
    }

    private var headerStrip: some View {
        HStack(spacing: N4TokensGen.spaceS2) {
            Button(action: onToggleExpanded) {
                HStack(spacing: 6) {
                    Image(systemName: "arrow.up.arrow.down.circle.fill")
                        .font(.system(size: 14, weight: .semibold))
                        .foregroundStyle(queue.activeCount > 0 ? n4.stageAccent : n4.stageMuted)
                    Text(L10n.t("传输队列"))
                        .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                        .foregroundStyle(n4.stageText)
                    statusSummaryPill
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            Spacer(minLength: 4)

            if queue.hasResumableJobs {
                let chipShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
                Button(action: onResumeAll) {
                    HStack(spacing: 4) {
                        Image(systemName: "play.fill")
                            .font(.system(size: 10, weight: .semibold))
                        Text(L10n.t("继续全部"))
                            .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                    }
                    .foregroundStyle(canResume ? n4.stageAccentText : n4.stageMuted)
                    .padding(.horizontal, N4TokensGen.spaceS2)
                    .frame(minHeight: 28)
                    .background(canResume ? n4.stageAccent : n4.stageRaised, in: chipShape)
                    .overlay(chipShape.stroke(canResume ? n4.stageAccent : n4.stageBorder, lineWidth: 1))
                }
                .buttonStyle(.plain)
                .disabled(!canResume)
            }

            if queue.hasClearableJobs {
                let chipShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
                Button(action: onClearCompleted) {
                    Text(L10n.t("清空已完成"))
                        .font(.system(size: N4TokensGen.textXs, weight: .medium))
                        .foregroundStyle(n4.stageMuted)
                        .padding(.horizontal, N4TokensGen.spaceS2)
                        .frame(minHeight: 28)
                        .background(n4.stageRaised, in: chipShape)
                        .overlay(chipShape.stroke(n4.stageBorder, lineWidth: 1))
                }
                .buttonStyle(.plain)
            }

            Button(action: onToggleExpanded) {
                HStack(spacing: 3) {
                    Text(queue.expanded ? L10n.t("收起") : L10n.t("展开"))
                        .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                    Image(systemName: queue.expanded ? "chevron.down" : "chevron.up")
                        .font(.system(size: 12, weight: .semibold))
                }
                .foregroundStyle(n4.stageAccent)
                .padding(.horizontal, N4TokensGen.spaceS2)
                .frame(minHeight: 30)
            }
            .buttonStyle(.plain)
        }
        .padding(.horizontal, N4TokensGen.spaceS3)
        .padding(.vertical, N4TokensGen.spaceS2)
    }

    private var statusSummaryPill: some View {
        let text: String = {
            if queue.jobs.isEmpty { return L10n.t("暂无任务") }
            if queue.activeCount > 0 { return L10n.f("进行中 %ld", queue.activeCount) }
            if queue.resumableCount > 0 { return L10n.f("可续传 %ld", queue.resumableCount) }
            return L10n.f("共 %ld 项", queue.jobs.count)
        }()
        let highlight = queue.activeCount > 0 || queue.resumableCount > 0
        let fg = highlight ? n4.stageAccent : n4.stageMuted
        let bg = highlight ? n4.stageAccent.opacity(0.16) : n4.stageRaised
        return Text(text)
            .font(.system(size: N4TokensGen.textXs, weight: .semibold))
            .foregroundStyle(fg)
            .lineLimit(1)
            .padding(.horizontal, N4TokensGen.spaceS2)
            .padding(.vertical, 3)
            .background(bg, in: Capsule())
    }

    private func jobRow(_ job: FileTransferJob) -> some View {
        let shape = RoundedRectangle(cornerRadius: N4TokensGen.radiusMd, style: .continuous)
        let dirIcon = job.direction == .upload ? "arrow.up.circle.fill" : "arrow.down.circle.fill"
        let dirColor: Color = {
            switch job.status {
            case .failed: return n4.stageDanger
            case .canceled: return n4.stageWarning
            case .completed: return n4.stageAccent
            case .queued, .running: return n4.stageAccent
            }
        }()

        return VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: N4TokensGen.spaceS2) {
                Image(systemName: dirIcon)
                    .font(.system(size: 16, weight: .semibold))
                    .foregroundStyle(dirColor)

                VStack(alignment: .leading, spacing: 2) {
                    Text(job.title)
                        .font(.system(size: N4TokensGen.textSm, weight: .semibold))
                        .foregroundStyle(n4.stageText)
                        .lineLimit(1)
                    Text(jobDetailLine(job))
                        .font(.system(size: N4TokensGen.textXs, design: .monospaced))
                        .foregroundStyle(job.status == .failed ? n4.stageDanger : n4.stageMuted)
                        .lineLimit(1)
                }

                Spacer(minLength: 4)

                jobStatusBadge(job)

                if job.canResume && canResume {
                    let chipShape = RoundedRectangle(cornerRadius: N4TokensGen.radiusSm, style: .continuous)
                    Button {
                        onResumeJob(job.id)
                    } label: {
                        HStack(spacing: 3) {
                            Image(systemName: "play.fill")
                                .font(.system(size: 10, weight: .semibold))
                            Text(L10n.t("恢复"))
                                .font(.system(size: N4TokensGen.textXs, weight: .semibold))
                        }
                        .foregroundStyle(n4.stageAccent)
                        .padding(.horizontal, N4TokensGen.spaceS2)
                        .frame(minHeight: 26)
                        .background(n4.stageAccent.opacity(0.14), in: chipShape)
                        .overlay(chipShape.stroke(n4.stageAccent.opacity(0.45), lineWidth: 1))
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(L10n.t("恢复"))
                }

                if job.isActive {
                    Button {
                        onCancelJob(job.id)
                    } label: {
                        Image(systemName: "xmark.circle.fill")
                            .font(.system(size: 18))
                            .foregroundStyle(n4.stageMuted)
                            .frame(width: 28, height: 28)
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(L10n.t("取消"))
                }
            }

            if job.isActive {
                ProgressView(value: job.progress, total: 1.0)
                    .tint(n4.stageAccent)
            }
        }
        .padding(.horizontal, N4TokensGen.spaceS3)
        .padding(.vertical, N4TokensGen.spaceS2)
        .background(n4.stageRaised, in: shape)
        .overlay(shape.stroke(job.status == .failed ? n4.stageDanger.opacity(0.45) : n4.stageBorder, lineWidth: 1))
    }

    private func jobDetailLine(_ job: FileTransferJob) -> String {
        if let err = job.error, !err.isEmpty, job.status == .failed {
            return err
        }
        let dirArrow = job.direction == .upload ? "→" : "←"
        let dest = job.destSummary.isEmpty ? "" : " \(dirArrow) \(job.destSummary)"
        if job.totalBytes > 0 {
            let pct = Int((job.progress * 100).rounded())
            return "\(FSPathHelper.formatSize(job.transferredBytes)) / \(FSPathHelper.formatSize(job.totalBytes)) · \(pct)%\(dest)"
        }
        if !job.currentFileName.isEmpty {
            return "\(job.currentFileName)\(dest)"
        }
        return job.destSummary.isEmpty ? "--" : "\(dirArrow) \(job.destSummary)"
    }

    private func jobStatusBadge(_ job: FileTransferJob) -> some View {
        let (label, fg, bg): (String, Color, Color) = {
            switch job.status {
            case .queued:
                return (L10n.t("排队中"), n4.stageMuted, n4.stageBg)
            case .running:
                return (L10n.t("传输中"), n4.stageAccent, n4.stageAccent.opacity(0.16))
            case .completed:
                return (L10n.t("已完成"), n4.stageAccent, n4.stageAccent.opacity(0.16))
            case .failed:
                return (L10n.t("失败"), n4.stageDanger, n4.stageDanger.opacity(0.16))
            case .canceled:
                return (L10n.t("已取消"), n4.stageWarning, n4.stageWarning.opacity(0.16))
            }
        }()
        return Text(label)
            .font(.system(size: N4TokensGen.textXs, weight: .semibold))
            .foregroundStyle(fg)
            .padding(.horizontal, N4TokensGen.spaceS2)
            .padding(.vertical, 3)
            .background(bg, in: Capsule())
    }
}
