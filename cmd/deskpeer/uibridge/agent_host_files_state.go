package uibridge

import "strings"

// AgentHostRootState represents a quick-access folder or drive on the remote host.
type AgentHostRootState struct {
	ID    string
	Label string
	Path  string
	Kind  string // "workspace", "all", "quick", "drive"
}

// AgentHostEntryState represents a single file or directory inside the remote host file picker.
type AgentHostEntryState struct {
	Name      string
	Path      string
	IsDir     bool
	Size      int64
	ModTime   int64
	IsImage   bool
	Hidden    bool
	Attached  bool
	Attaching bool
}

// AgentHostFilePickerState holds the remote host file browser modal state.
type AgentHostFilePickerState struct {
	Open          bool
	Loading       bool
	ErrorText     string
	CurrentPath   string
	ParentPath    string
	Query         string
	Truncated     bool
	AttachedCount int
	Roots         []AgentHostRootState
	Entries       []AgentHostEntryState
}

// HasAllDisksRoot reports whether the host root list exposes the virtual All Disks root.
func (s AgentHostFilePickerState) HasAllDisksRoot() bool {
	for _, r := range s.Roots {
		if r.Kind == "all" || r.ID == "all_disks" {
			return true
		}
	}
	return false
}

// CanGoUp reports whether the user can navigate to a parent directory or root list.
func (s AgentHostFilePickerState) CanGoUp() bool {
	if strings.TrimSpace(s.CurrentPath) == "" {
		return false
	}
	return strings.TrimSpace(s.ParentPath) != "" || s.HasAllDisksRoot()
}

// FormatHostRootLabel returns a localized label for standard remote host quick roots.
func FormatHostRootLabel(id, kind, label string, tr func(string) string) string {
	if tr == nil {
		tr = func(s string) string { return s }
	}
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "workspace":
		return tr("Workspace")
	case "all_disks":
		return tr("All Disks")
	case "desktop":
		return tr("Desktop")
	case "downloads":
		return tr("Downloads")
	case "documents":
		return tr("Documents")
	case "pictures":
		return tr("Pictures")
	case "home":
		return tr("Home")
	}
	if strings.EqualFold(strings.TrimSpace(kind), "workspace") {
		return tr("Workspace")
	}
	if strings.EqualFold(strings.TrimSpace(kind), "all") {
		return tr("All Disks")
	}
	return strings.TrimSpace(label)
}

// FilterHostFileEntries filters directory entries case-insensitively by name substring.
func FilterHostFileEntries(entries []AgentHostEntryState, query string) []AgentHostEntryState {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return entries
	}
	out := make([]AgentHostEntryState, 0, len(entries))
	for _, e := range entries {
		if strings.Contains(strings.ToLower(e.Name), q) {
			out = append(out, e)
		}
	}
	return out
}

func fillHostFilePickerActionDefaults(out *AgentCockpitActions) {
	if out.OpenHostFilePicker == nil {
		out.OpenHostFilePicker = func() {}
	}
	if out.CloseHostFilePicker == nil {
		out.CloseHostFilePicker = func() {}
	}
	if out.BrowseHostFiles == nil {
		out.BrowseHostFiles = func(string, bool) {}
	}
	if out.ChangeHostFileQuery == nil {
		out.ChangeHostFileQuery = func(string) {}
	}
	if out.AttachHostFile == nil {
		out.AttachHostFile = func(string) {}
	}
}
