package agentapp

import (
	"syngnat.top/deskpeer/internal/protocol"
)

func compactCrewSummaryAtLevel(sum protocol.AgentCrewRunSummary, level int) protocol.AgentCrewRunSummary {
	cp := sum
	cp.AllowedAgents = append([]string(nil), sum.AllowedAgents...)
	cp.ConflictFiles = append([]string(nil), sum.ConflictFiles...)

	noteLimit := 512
	specLimit := 512
	switch {
	case level == 1:
		noteLimit = 200
		specLimit = 120
	case level == 2:
		noteLimit = 96
		specLimit = 0
	case level >= 3:
		noteLimit = 0
		specLimit = 0
	}

	cp.Objective = truncateUTF8String(cp.Objective, max(noteLimit, 120))
	cp.StatusNote = truncateUTF8String(cp.StatusNote, noteLimit)
	cp.Error = truncateUTF8String(cp.Error, max(noteLimit, 96))

	if len(cp.ConflictFiles) > 16 && level >= 1 {
		limit := 16
		if level >= 2 {
			limit = 4
		}
		cp.ConflictFiles = cp.ConflictFiles[:min(len(cp.ConflictFiles), limit)]
	}

	if len(sum.Tasks) > 0 {
		tasks := make([]protocol.AgentCrewTask, len(sum.Tasks))
		for i, t := range sum.Tasks {
			tc := t
			tc.Title = truncateUTF8String(tc.Title, 120)
			tc.Spec = truncateUTF8String(tc.Spec, specLimit)
			tc.Result = truncateUTF8String(tc.Result, noteLimit)
			tc.ProgressNote = truncateUTF8String(tc.ProgressNote, noteLimit)
			if level >= 2 {
				tc.Deps = nil
			} else {
				tc.Deps = append([]string(nil), t.Deps...)
			}
			tasks[i] = tc
		}
		cp.Tasks = tasks
	}

	if len(sum.Workers) > 0 {
		workers := make([]protocol.AgentCrewWorker, len(sum.Workers))
		for i, w := range sum.Workers {
			wc := w
			wc.Label = truncateUTF8String(wc.Label, 80)
			wc.ProgressNote = truncateUTF8String(wc.ProgressNote, noteLimit)
			wc.LatestMail = truncateUTF8String(wc.LatestMail, noteLimit)
			wc.Error = truncateUTF8String(wc.Error, noteLimit)
			if level >= 2 {
				wc.PendingApproval = nil
				wc.PendingQuestion = nil
			} else if level == 1 {
				if wc.PendingApproval != nil {
					ap := *wc.PendingApproval
					ap.Detail = truncateUTF8String(ap.Detail, 120)
					wc.PendingApproval = &ap
				}
				if wc.PendingQuestion != nil {
					qp := *wc.PendingQuestion
					qp.Message = truncateUTF8String(qp.Message, 120)
					wc.PendingQuestion = &qp
				}
			}
			workers[i] = wc
		}
		cp.Workers = workers
	}

	if len(sum.Gates) > 0 {
		gates := make([]protocol.AgentCrewGate, len(sum.Gates))
		for i, g := range sum.Gates {
			gc := g
			gc.Question = truncateUTF8String(gc.Question, max(noteLimit, 120))
			gc.Resolution = truncateUTF8String(gc.Resolution, noteLimit)
			if level >= 2 && len(gc.Options) > 4 {
				gc.Options = append([]string(nil), gc.Options[:4]...)
			} else {
				gc.Options = append([]string(nil), g.Options...)
			}
			gates[i] = gc
		}
		cp.Gates = gates
	}

	if level >= 4 {
		cp.Tasks = nil
		cp.Workers = nil
		cp.Gates = nil
		cp.ConflictFiles = nil
	}
	return cp
}

func compactCrewSummariesForFrame(crews []protocol.AgentCrewRunSummary, level int) []protocol.AgentCrewRunSummary {
	if len(crews) == 0 {
		return nil
	}
	out := make([]protocol.AgentCrewRunSummary, len(crews))
	for i, c := range crews {
		effLevel := level
		if isTerminalCrewStatus(c.Status) && effLevel < 2 {
			effLevel = 2
		}
		out[i] = compactCrewSummaryAtLevel(c, effLevel)
	}
	return out
}

func fitCrewSnapshotMessageToFrame(msg protocol.AgentMessage, maxBytes int) ([]byte, bool) {
	if msg.Crew == nil {
		return nil, false
	}
	trimmed := msg
	for level := 0; level <= 3; level++ {
		compacted := compactCrewSummaryAtLevel(*msg.Crew, level)
		trimmed.Crew = &compacted
		if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
			return wire, true
		}
	}
	compacted := compactCrewSummaryAtLevel(*msg.Crew, 3)
	for len(compacted.Workers) > 0 || len(compacted.Tasks) > 0 {
		if len(compacted.Workers) > 0 {
			compacted.Workers = compacted.Workers[:len(compacted.Workers)/2]
		}
		if len(compacted.Tasks) > 0 {
			compacted.Tasks = compacted.Tasks[:len(compacted.Tasks)/2]
		}
		trimmed.Crew = &compacted
		if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
			return wire, true
		}
	}
	minimal := compactCrewSummaryAtLevel(*msg.Crew, 4)
	trimmed.Crew = &minimal
	if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
		return wire, true
	}
	return nil, false
}

func fitCrewListMessageToFrame(msg protocol.AgentMessage, maxBytes int) ([]byte, bool) {
	trimmed := msg
	for level := 1; level <= 4; level++ {
		trimmed.Crews = compactCrewSummariesForFrame(msg.Crews, level)
		if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
			return wire, true
		}
	}
	for len(trimmed.Crews) > 0 {
		trimmed.Crews = trimmed.Crews[:len(trimmed.Crews)/2]
		if wire, err := protocol.MarshalAgentMessage(trimmed); err == nil && len(wire) <= maxBytes {
			return wire, true
		}
	}
	return nil, false
}
