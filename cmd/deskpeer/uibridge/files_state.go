package uibridge

// FilePaneRoot is one quick-access shortcut or mounted drive pill in a file
// manager pane.
type FilePaneRoot struct {
	ID     string
	Label  string
	Path   string
	Kind   string // "all" | "quick" | "drive"
	Active bool
}

// FilePaneBreadcrumb is one clickable segment in a pane's path bar.
type FilePaneBreadcrumb struct {
	Label string
	Path  string
}

// FilePaneDragPayload carries the source side and path when dragging a file or
// folder between the Local and Remote panes inside the dual-pane file manager.
type FilePaneDragPayload struct {
	Side string // "local" | "remote"
	Path string
}

// FilePaneEntry is one file or directory row inside a file manager pane.
type FilePaneEntry struct {
	Name        string
	Path        string
	IsDir       bool
	SizeLabel   string
	ModTimeText string
	Selected    bool
}

// FilePaneState holds the read-only snapshot for either the Local or Remote
// pane of the dual-pane file manager.
type FilePaneState struct {
	Side          string // "local" | "remote"
	Title         string
	Badge         string
	CurrentPath   string
	ParentPath    string
	CanGoUp       bool
	Roots         []FilePaneRoot
	Breadcrumbs   []FilePaneBreadcrumb
	Filter        string
	Entries           []FilePaneEntry
	SelectedCount     int
	SelectedSizeLabel string
	TotalCount        int
	AllSelected       bool
	Loading       bool
	ErrorText     string
	EmptyHint     string
	ActionEnabled bool
}

// FileTransferTaskState is one entry inside the collapsible transfer queue.
type FileTransferTaskState struct {
	ID         string
	Direction  string // "upload" | "download"
	Name       string
	TargetDir  string
	LocalPath  string
	Status     string // "queued" | "active" | "done" | "failed" | "canceled"
	Detail     string
	Progress   float64
	SentBytes  int64
	TotalBytes int64
	Tone       ToastTone
	CanCancel  bool
	CanResume  bool
	CanOpenDir bool
}

// FileManagerModalState describes an open Mkdir / Rename / Delete confirmation
// modal inside the dual-pane file manager.
type FileManagerModalState struct {
	Kind       string // "" | "mkdir" | "rename" | "delete"
	Side       string // "local" | "remote"
	Title      string
	Message    string
	InputValue string
	Busy       bool
	ErrorText  string
}

// FileManagerState holds the full snapshot for the dual-pane file manager
// (used both in standalone SessionKindFiles and as an in-session overlay).
type FileManagerState struct {
	Open             bool
	Standalone       bool
	Ready            bool
	FSSupported      bool
	Disabled         bool
	Local            FilePaneState
	Remote           FilePaneState
	QueueExpanded    bool
	ActiveTaskCount  int
	QueuedTaskCount  int
	DoneTaskCount    int
	ResumableCount   int
	CanResumeAll     bool
	QueueSummaryText string
	Tasks            []FileTransferTaskState
	Modal            FileManagerModalState
}

// FileManagerActions defines all UI callbacks for the dual-pane file manager.
type FileManagerActions struct {
	ToggleOpen       func()
	Close            func()
	SelectRoot       func(side, path string)
	Navigate         func(side, path string)
	GoUp             func(side string)
	Refresh          func(side string)
	SetFilter        func(side, query string)
	ToggleSelect     func(side, path string)
	ToggleSelectAll  func(side string)
	ClickRow         func(side, path string, isDir bool)
	OpenDir          func(side, path string)
	UploadSelected   func()
	DownloadSelected func()
	OpenMkdir        func(side string)
	OpenRename       func(side string)
	OpenDelete       func(side string)
	SetModalInput    func(value string)
	SubmitModal      func()
	CloseModal       func()
	ToggleQueue      func()
	ClearCompleted   func()
	CancelTask       func(id string)
	ResumeTask       func(id string)
	ResumeAllTasks   func()
	OpenLocalPath          func(path string)
	QuickSendLegacy        func()
	DropLocalFilesToRemote func(paths []string)
	DragUploadFromLocal    func(path string)
	DragDownloadFromRemote func(path string)
}

func (a FileManagerActions) Safe() FileManagerActions {
	out := a
	if out.ToggleOpen == nil {
		out.ToggleOpen = func() {}
	}
	if out.Close == nil {
		out.Close = func() {}
	}
	if out.SelectRoot == nil {
		out.SelectRoot = func(string, string) {}
	}
	if out.Navigate == nil {
		out.Navigate = func(string, string) {}
	}
	if out.GoUp == nil {
		out.GoUp = func(string) {}
	}
	if out.Refresh == nil {
		out.Refresh = func(string) {}
	}
	if out.SetFilter == nil {
		out.SetFilter = func(string, string) {}
	}
	if out.ToggleSelect == nil {
		out.ToggleSelect = func(string, string) {}
	}
	if out.ToggleSelectAll == nil {
		out.ToggleSelectAll = func(string) {}
	}
	if out.ClickRow == nil {
		out.ClickRow = func(string, string, bool) {}
	}
	if out.OpenDir == nil {
		out.OpenDir = func(string, string) {}
	}
	if out.UploadSelected == nil {
		out.UploadSelected = func() {}
	}
	if out.DownloadSelected == nil {
		out.DownloadSelected = func() {}
	}
	if out.OpenMkdir == nil {
		out.OpenMkdir = func(string) {}
	}
	if out.OpenRename == nil {
		out.OpenRename = func(string) {}
	}
	if out.OpenDelete == nil {
		out.OpenDelete = func(string) {}
	}
	if out.SetModalInput == nil {
		out.SetModalInput = func(string) {}
	}
	if out.SubmitModal == nil {
		out.SubmitModal = func() {}
	}
	if out.CloseModal == nil {
		out.CloseModal = func() {}
	}
	if out.ToggleQueue == nil {
		out.ToggleQueue = func() {}
	}
	if out.ClearCompleted == nil {
		out.ClearCompleted = func() {}
	}
	if out.CancelTask == nil {
		out.CancelTask = func(string) {}
	}
	if out.ResumeTask == nil {
		out.ResumeTask = func(string) {}
	}
	if out.ResumeAllTasks == nil {
		out.ResumeAllTasks = func() {}
	}
	if out.OpenLocalPath == nil {
		out.OpenLocalPath = func(string) {}
	}
	if out.QuickSendLegacy == nil {
		out.QuickSendLegacy = func() {}
	}
	if out.DropLocalFilesToRemote == nil {
		out.DropLocalFilesToRemote = func([]string) {}
	}
	if out.DragUploadFromLocal == nil {
		out.DragUploadFromLocal = func(string) {}
	}
	if out.DragDownloadFromRemote == nil {
		out.DragDownloadFromRemote = func(string) {}
	}
	return out
}
