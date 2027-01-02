package uibridge

import "testing"

func groupNames(groups []AgentProjectGroup) map[string]bool {
	out := make(map[string]bool, len(groups))
	for _, group := range groups {
		out[group.Name] = true
	}
	return out
}

func TestBuildAgentProjectTreeScopesWorkspacesToSelectedAgent(t *testing.T) {
	discovered := []AgentDiscoveredWorkspaceOption{
		{Path: `D:\Work\CodeRepos\deskpeer`, AgentIDs: []string{"agy", "codex"}, Allowed: true, SessionCount: 2, LastUsedAt: 100},
		{Path: `D:\Work\CodeRepos\codex-only`, AgentIDs: []string{"codex"}, Allowed: true, SessionCount: 1, LastUsedAt: 200},
		{Path: `D:\Work\CodeRepos\agy-only`, AgentIDs: []string{"agy"}, Allowed: true, SessionCount: 1, LastUsedAt: 150},
	}
	allowedRoots := []string{
		`D:\Work\CodeRepos\deskpeer`,
		`D:\Work\CodeRepos\codex-only`,
		`D:\Work\CodeRepos\global-root`,
	}
	sessions := []AgentHistoryOption{
		{AgentID: "agy", Cwd: `D:\Work\CodeRepos\deskpeer`, ConversationID: "agy-1", Title: "Agy Desk", UpdatedAt: 300},
		{AgentID: "agy", Cwd: `D:\Work\CodeRepos\agy-only`, ConversationID: "agy-2", Title: "Agy Only", UpdatedAt: 250},
		{AgentID: "codex", Cwd: `D:\Work\CodeRepos\codex-only`, ConversationID: "codex-1", Title: "Codex Only", UpdatedAt: 400},
		{AgentID: "codex", Cwd: `D:\Work\CodeRepos\codex-session-only`, ConversationID: "codex-2", Title: "Codex Session Only", UpdatedAt: 500},
	}

	agyGroups := BuildAgentProjectTree("agy", `D:\Work\CodeRepos\deskpeer`, discovered, allowedRoots, sessions, "", "")
	agyNames := groupNames(agyGroups)
	if len(agyGroups) != 2 || !agyNames["deskpeer"] || !agyNames["agy-only"] {
		t.Fatalf("agy groups = %+v, want only deskpeer and agy-only", agyGroups)
	}
	for _, forbidden := range []string{"codex-only", "global-root", "codex-session-only"} {
		if agyNames[forbidden] {
			t.Fatalf("agy sidebar leaked codex/global workspace %q: %+v", forbidden, agyGroups)
		}
	}

	codexGroups := BuildAgentProjectTree("codex", "", discovered, allowedRoots, sessions, "", "")
	codexNames := groupNames(codexGroups)
	if len(codexGroups) != 3 || !codexNames["deskpeer"] || !codexNames["codex-only"] || !codexNames["codex-session-only"] {
		t.Fatalf("codex groups = %+v, want deskpeer, codex-only, codex-session-only", codexGroups)
	}
	for _, forbidden := range []string{"agy-only", "global-root"} {
		if codexNames[forbidden] {
			t.Fatalf("codex sidebar leaked agy/global workspace %q: %+v", forbidden, codexGroups)
		}
	}
}

func TestBuildAgentProjectTreeFallsBackToAllowedRootsWhenCatalogHasNoDiscoveredWorkspaces(t *testing.T) {
	allowedRoots := []string{`D:\Work\CodeRepos\alpha`, `D:\Work\CodeRepos\beta`, `C:\`, `D:\`, `/`}
	groups := BuildAgentProjectTree("agy", "", nil, allowedRoots, nil, "", "")
	names := groupNames(groups)
	if len(groups) != 2 || !names["alpha"] || !names["beta"] {
		t.Fatalf("fallback groups = %+v, want only non-drive allowed roots alpha and beta", groups)
	}
}

func TestBuildAgentProjectTreeDoesNotLeakAllowedRootsWhenOnlyOtherAgentsHaveWorkspaces(t *testing.T) {
	discovered := []AgentDiscoveredWorkspaceOption{
		{Path: `D:\Work\CodeRepos\codex-only`, AgentIDs: []string{"codex"}, Allowed: true, SessionCount: 1, LastUsedAt: 100},
	}
	allowedRoots := []string{`D:\Work\CodeRepos\alpha`, `D:\Work\CodeRepos\beta`}
	groups := BuildAgentProjectTree("agy", "", discovered, allowedRoots, nil, "", "")
	if len(groups) != 0 {
		t.Fatalf("empty agy sidebar leaked global allowed roots: %+v", groups)
	}
}

func TestBuildAgentProjectTreeHidesEmptyUmbrellaParent(t *testing.T) {
	discovered := []AgentDiscoveredWorkspaceOption{
		{Path: `D:\Work`, AgentIDs: []string{"claude"}, Allowed: true},
		{Path: `D:\Work\CodeRepos\deskpeer`, AgentIDs: []string{"claude"}, Allowed: true, SessionCount: 1, LastUsedAt: 100},
	}
	groups := BuildAgentProjectTree("claude", "", discovered, nil, nil, "", "")
	names := groupNames(groups)
	if len(groups) != 1 || !names["deskpeer"] || names["Work"] {
		t.Fatalf("umbrella parent was not pruned: %+v", groups)
	}
}

func TestBuildAgentProjectTreeKeepsLegacyWorkspacesWithoutAgentIDs(t *testing.T) {
	discovered := []AgentDiscoveredWorkspaceOption{
		{Path: `/work/legacy`, Allowed: true},
	}
	groups := BuildAgentProjectTree("agy", "", discovered, nil, nil, "", "")
	if len(groups) != 1 || groups[0].Name != "legacy" {
		t.Fatalf("legacy workspace without agent_ids = %+v, want kept", groups)
	}
}

func TestBuildAgentProjectTreeArchiveFilterAndEmptyVisibility(t *testing.T) {
	discovered := []AgentDiscoveredWorkspaceOption{
		{Path: "/work/active", AgentIDs: []string{"codex"}, Allowed: true, SessionCount: 1, LastUsedAt: 200},
		{Path: "/work/empty", AgentIDs: []string{"codex"}, Allowed: true, SessionCount: 0},
	}
	allowedRoots := []string{"/work/fallback"}
	sessions := []AgentHistoryOption{
		{AgentID: "codex", Cwd: "/work/active", ConversationID: "active-1", Title: "Active", UpdatedAt: 300},
		{AgentID: "codex", Cwd: "/work/active", ConversationID: "archived-active", Title: "Archived Active", UpdatedAt: 280, Archived: true},
		{AgentID: "codex", Cwd: "/work/old", ConversationID: "archived-old", Title: "Archived Old", UpdatedAt: 250, Archived: true},
	}

	activeGroups := BuildAgentProjectTree("codex", "/work/active", discovered, allowedRoots, sessions, "", "")
	if len(activeGroups) != 2 {
		t.Fatalf("default groups = %+v, want active + empty", activeGroups)
	}
	for _, grp := range activeGroups {
		if grp.Name == "old" {
			t.Fatalf("archived-only workspace leaked into default tree: %+v", activeGroups)
		}
		if grp.Name == "active" && (len(grp.Sessions) != 1 || grp.Sessions[0].ConversationID != "active-1") {
			t.Fatalf("default active sessions = %+v", grp.Sessions)
		}
	}

	hiddenEmpty := BuildAgentProjectTree("codex", "/work/active", discovered, allowedRoots, sessions, "", "", AgentProjectTreeOptions{HideEmpty: true})
	if len(hiddenEmpty) != 1 || hiddenEmpty[0].Name != "active" {
		t.Fatalf("hide-empty groups = %+v, want only active", hiddenEmpty)
	}

	archivedGroups := BuildAgentProjectTree("codex", "/work/active", discovered, allowedRoots, sessions, "", "", AgentProjectTreeOptions{ArchiveFilter: "archived"})
	archivedNames := groupNames(archivedGroups)
	if len(archivedGroups) != 2 || !archivedNames["active"] || !archivedNames["old"] || archivedNames["empty"] {
		t.Fatalf("archived groups = %+v, want active + old only", archivedGroups)
	}
	for _, grp := range archivedGroups {
		if len(grp.Sessions) != 1 || !grp.Sessions[0].Archived {
			t.Fatalf("archived group %s sessions = %+v", grp.Name, grp.Sessions)
		}
	}

	allGroups := BuildAgentProjectTree("codex", "/work/active", discovered, allowedRoots, sessions, "", "", AgentProjectTreeOptions{ArchiveFilter: "all", HideEmpty: true})
	allNames := groupNames(allGroups)
	if len(allGroups) != 2 || !allNames["active"] || !allNames["old"] || allNames["empty"] {
		t.Fatalf("all+hide-empty groups = %+v, want active + old only", allGroups)
	}
	for _, grp := range allGroups {
		if grp.Name == "active" && len(grp.Sessions) != 2 {
			t.Fatalf("all+active sessions = %+v, want active and archived", grp.Sessions)
		}
	}

	archivedEmpty := BuildAgentProjectTree("codex", "", discovered, allowedRoots, nil, "", "", AgentProjectTreeOptions{ArchiveFilter: "archived"})
	if len(archivedEmpty) != 0 {
		t.Fatalf("archived mode leaked discovered/allowed workspaces without archived sessions: %+v", archivedEmpty)
	}

	keptCurrent := BuildAgentProjectTree(
		"codex", "/work/empty",
		[]AgentDiscoveredWorkspaceOption{
			{Path: "/work/empty", AgentIDs: []string{"codex"}, Allowed: true, SessionCount: 0},
		},
		allowedRoots, nil, "", "", AgentProjectTreeOptions{HideEmpty: true},
	)
	if len(keptCurrent) != 1 || keptCurrent[0].Name != "empty" || !keptCurrent[0].IsCurrent {
		t.Fatalf("hide-empty should keep current workspace: %+v", keptCurrent)
	}

	knownSessionCountOnly := BuildAgentProjectTree(
		"codex", "", []AgentDiscoveredWorkspaceOption{
			{Path: "/work/has-history", AgentIDs: []string{"codex"}, Allowed: true, SessionCount: 3},
		},
		nil, nil, "", "", AgentProjectTreeOptions{HideEmpty: true},
	)
	if len(knownSessionCountOnly) != 1 || knownSessionCountOnly[0].Name != "has-history" {
		t.Fatalf("hide-empty must keep workspaces with known sessions even when rows are not loaded: %+v", knownSessionCountOnly)
	}
}

func TestFilterAgentHistoryArchiveCountsAndModes(t *testing.T) {
	sessions := []AgentHistoryOption{
		{AgentID: "codex", Cwd: "/work/a", ConversationID: "a-cli", Origin: "cli", UpdatedAt: 300},
		{AgentID: "codex", Cwd: "/work/a", ConversationID: "a-arch", Origin: "cli", Archived: true, UpdatedAt: 250},
		{AgentID: "codex", Cwd: "/work/a", ConversationID: "a-client", Origin: "client", UpdatedAt: 200},
		{AgentID: "codex", Cwd: "/work/b", ConversationID: "b-arch", Origin: "client", Archived: true, UpdatedAt: 100},
	}

	active := FilterAgentHistory(sessions, "codex", "/work/a", false, "", "")
	if len(active.Items) != 2 || active.WorkspaceCount != 2 || active.AllCount != 2 || active.ActiveCount != 2 || active.ArchivedCount != 1 || active.CLICount != 1 || active.ClientCount != 1 {
		t.Fatalf("active filter result = %+v", active)
	}
	archived := FilterAgentHistory(sessions, "codex", "/work/a", false, "", "", "archived")
	if len(archived.Items) != 1 || archived.Items[0].ConversationID != "a-arch" || archived.WorkspaceCount != 1 || archived.AllCount != 2 || archived.ActiveCount != 2 || archived.ArchivedCount != 1 || archived.CLICount != 1 || archived.ClientCount != 0 {
		t.Fatalf("archived filter result = %+v", archived)
	}
	all := FilterAgentHistory(sessions, "codex", "/work/a", false, "", "", "all")
	if len(all.Items) != 3 || all.WorkspaceCount != 3 || all.AllCount != 4 || all.CLICount != 2 || all.ClientCount != 1 {
		t.Fatalf("all filter result = %+v", all)
	}
	allWorkspaces := FilterAgentHistory(sessions, "codex", "/work/a", true, "", "", "all")
	if len(allWorkspaces.Items) != 4 || allWorkspaces.WorkspaceCount != 3 || allWorkspaces.AllCount != 4 || allWorkspaces.ActiveCount != 2 || allWorkspaces.ArchivedCount != 2 || allWorkspaces.CLICount != 2 || allWorkspaces.ClientCount != 2 {
		t.Fatalf("all workspaces result = %+v", allWorkspaces)
	}
}

func TestBuildAgentProjectTreeAndFilterHistorySortPinnedFirstAndCheckAllowedRoots(t *testing.T) {
	allowedRoots := []string{"/work/allowed"}
	sessions := []AgentHistoryOption{
		{AgentID: "agy", Cwd: "/work/allowed", ConversationID: "newer-unpinned", Title: "Newer Unpinned", UpdatedAt: 500, Pinned: false},
		{AgentID: "agy", Cwd: "/work/allowed", ConversationID: "older-pinned", Title: "Older Pinned", UpdatedAt: 200, Pinned: true},
		{AgentID: "agy", Cwd: "/work/outside", ConversationID: "outside-sess", Title: "Outside Root", UpdatedAt: 400, Archived: true},
	}

	groups := BuildAgentProjectTree("agy", "", nil, allowedRoots, sessions, "", "", AgentProjectTreeOptions{ArchiveFilter: "all"})
	if len(groups) != 2 {
		t.Fatalf("expected 2 groups, got %+v", groups)
	}
	var allowedGrp, outsideGrp *AgentProjectGroup
	for i := range groups {
		switch groups[i].Path {
		case "/work/allowed":
			allowedGrp = &groups[i]
		case "/work/outside":
			outsideGrp = &groups[i]
		}
	}
	if allowedGrp == nil || !allowedGrp.Allowed {
		t.Fatalf("expected /work/allowed Allowed=true, got %+v", allowedGrp)
	}
	if outsideGrp == nil || outsideGrp.Allowed {
		t.Fatalf("expected /work/outside Allowed=false against allowedRoots, got %+v", outsideGrp)
	}
	if len(allowedGrp.Sessions) != 2 || allowedGrp.Sessions[0].ConversationID != "older-pinned" {
		t.Fatalf("expected pinned session sorted first in project tree, got %+v", allowedGrp.Sessions)
	}

	filtered := FilterAgentHistory(sessions, "agy", "/work/allowed", false, "", "", "active")
	if len(filtered.Items) != 2 || filtered.Items[0].ConversationID != "older-pinned" {
		t.Fatalf("expected pinned session sorted first in FilterAgentHistory, got %+v", filtered.Items)
	}
}
