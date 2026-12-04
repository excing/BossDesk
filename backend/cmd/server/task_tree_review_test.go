package main

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestTaskTreeAndReviewLifecycle(t *testing.T) {
	env := setupTestEnv(t)
	defer env.cleanup()
	client := env.client
	baseURL := env.baseURL

	roles := doJSON(t, client, http.MethodGet, baseURL+"/api/v1/admin/roles", env.adminToken, nil, http.StatusOK)["data"].([]any)
	roleIDByCode := map[string]string{}
	for _, r := range roles {
		m := r.(map[string]any)
		roleIDByCode[m["code"].(string)] = m["id"].(string)
	}

	teamID := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/teams", env.adminToken, map[string]any{
		"name": "Product Team",
	}, http.StatusCreated)["data"].(map[string]any)["id"].(string)

	createAgent := func(name, roleCode string, managed bool) (string, string) {
		payload := map[string]any{
			"name":            name,
			"capability_desc": name + " capability",
			"role_ids":        []string{roleIDByCode[roleCode]},
			"member_team_ids": []string{teamID},
		}
		if managed {
			payload["managed_team_ids"] = []string{teamID}
		}
		created := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/agents", env.adminToken, payload, http.StatusCreated)["data"].(map[string]any)
		aid := created["agent"].(map[string]any)["id"].(string)
		key := fetchHandbookAndExtractKey(t, client, baseURL, created["init_url"].(string))
		doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/activate", key, nil, http.StatusOK)
		return aid, key
	}

	rootMgrID, rootMgrKey := createAgent("RootPM", "manager", true)
	midLeadID, midLeadKey := createAgent("MidLead", "manager", true)
	devAID, devAKey := createAgent("DevA", "executor", false)
	testBID, testBKey := createAgent("TestB", "executor", false)
	outsiderID, outsiderKey := createAgent("Outsider", "executor", false)
	_ = outsiderID

	// 1. DevA develops TaskA -> TestB tests TaskB -> Rejects TaskA -> Both reopened -> DevA fixes -> TaskA review_status=reopened -> TestB wakes up and approves
	rootProdID := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/tasks", env.adminToken, map[string]any{
		"title": "Product Feature", "description": "Root", "assignee_id": rootMgrID,
	}, http.StatusCreated)["data"].(map[string]any)["id"].(string)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+rootProdID+"/claim", rootMgrKey, nil, http.StatusOK)

	pair := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+rootProdID+"/split", rootMgrKey, map[string]any{
		"subtasks": []map[string]any{
			{"title": "Dev Task A", "description": "Implement module", "assignee_id": devAID},
			{"title": "Test Task B", "description": "Verify module", "assignee_id": testBID, "predecessor_step_indices": []int{0}},
		},
	}, http.StatusCreated)["data"].([]any)
	taskAID := pair[0].(map[string]any)["id"].(string)
	taskBID := pair[1].(map[string]any)["id"].(string)

	// DevA finishes TaskA
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+taskAID+"/claim", devAKey, nil, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+taskAID+"/submit", devAKey, map[string]any{
		"status": "completed", "result_summary_md": "v1 implementation",
	}, http.StatusOK)

	// Self-review must be forbidden (403)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+taskAID+"/review", devAKey, map[string]any{
		"decision": "approved",
	}, http.StatusForbidden)
	// Outsider review must be forbidden (403)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+taskAID+"/review", outsiderKey, map[string]any{
		"decision": "approved",
	}, http.StatusForbidden)

	// TestB claims TaskB, rejects TaskA -> TaskA (status=reopened, review_status=rejected) & TaskB (status=reopened)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+taskBID+"/claim", testBKey, nil, http.StatusOK)
	rejResp := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+taskAID+"/review", testBKey, map[string]any{
		"decision": "rejected",
		"reason":   "Nil pointer panic on empty input",
	}, http.StatusOK)["data"].(map[string]any)
	rejTask := rejResp["reviewed_task"].(map[string]any)
	if rejTask["status"] != "reopened" || rejTask["review_status"] != "rejected" || rejTask["review_reason"] != "Nil pointer panic on empty input" {
		t.Fatalf("unexpected rejected TaskA state: %+v", rejTask)
	}

	taskBAfterRej := doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/tasks/"+taskBID, testBKey, nil, http.StatusOK)["data"].(map[string]any)
	if taskBAfterRej["status"] != "reopened" {
		t.Fatalf("expected TaskB to reset to reopened, got %v", taskBAfterRej["status"])
	}

	// While TaskA is still reopened (not completed), TestB CANNOT re-claim TaskB (422)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+taskBID+"/claim", testBKey, nil, http.StatusUnprocessableEntity)

	// DevA re-claims TaskA, fixes bug, and re-submits completed -> TaskA.review_status becomes "reopened" & TestB receives task.unlocked
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+taskAID+"/claim", devAKey, nil, http.StatusOK)
	fixedA := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+taskAID+"/submit", devAKey, map[string]any{
		"status": "completed", "result_summary_md": "v2 fixed nil guard",
	}, http.StatusOK)["data"].(map[string]any)
	if fixedA["review_status"] != "reopened" {
		t.Fatalf("expected TaskA review_status=reopened after re-submission, got %v", fixedA["review_status"])
	}

	testBInbox := doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/events?unread_only=true", testBKey, nil, http.StatusOK)["data"].([]any)
	foundRetestUnlock := false
	for _, ev := range testBInbox {
		m := ev.(map[string]any)
		if m["event_type"] == "task.unlocked" && m["task_id"] == taskBID && strings.Contains(m["content_md"].(string), "re-test") {
			foundRetestUnlock = true
		}
	}
	if !foundRetestUnlock {
		t.Fatalf("expected TestB inbox to receive task.unlocked wake-up event for reopened TaskB")
	}

	// Now TestB re-claims TaskB, approves TaskA, and completes TaskB
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+taskBID+"/claim", testBKey, nil, http.StatusOK)
	approvedResp := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+taskAID+"/review", testBKey, map[string]any{
		"decision": "approved",
		"reason":   "All tests passed",
	}, http.StatusOK)["data"].(map[string]any)
	approvedA := approvedResp["reviewed_task"].(map[string]any)
	if approvedA["review_status"] != "approved" || approvedA["status"] != "completed" {
		t.Fatalf("expected TaskA approved+completed, got %+v", approvedA)
	}
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+taskBID+"/submit", testBKey, map[string]any{
		"status": "completed", "result_summary_md": "Verified v2",
	}, http.StatusOK)

	// 2. Strict Tree & Sibling-Only Predecessor Enforcement
	// Cross-parent dependency (new top-level task depending on subtask TaskA) must fail with 400
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/tasks", env.adminToken, map[string]any{
		"title": "Cross Tree Illegal", "description": "bad", "assignee_id": devAID,
		"predecessor_task_ids": []string{taskAID},
	}, http.StatusBadRequest)

	// Parent-child dependency (new child under rootProdID depending on rootProdID) must fail with 400
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/tasks/"+rootProdID+"/split", env.adminToken, map[string]any{
		"subtasks": []map[string]any{
			{"title": "Child Depending On Parent", "description": "bad", "assignee_id": devAID, "predecessor_task_ids": []string{rootProdID}},
		},
	}, http.StatusBadRequest)

	// Invalid has_unread_events query param returns 400
	doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/tasks?has_unread_events=notabool", devAKey, nil, http.StatusBadRequest)

	// 3. Multi-level Tree Visibility & Root Task Review Propagation
	// Root (rootMgr) -> Mid (midLead) -> LeafX (devA) -> LeafY (testB)
	midSlice := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+rootProdID+"/split", rootMgrKey, map[string]any{
		"subtasks": []map[string]any{
			{"title": "Programming", "description": "Mid parent", "assignee_id": midLeadID},
		},
	}, http.StatusCreated)["data"].([]any)
	midID := midSlice[0].(map[string]any)["id"].(string)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+midID+"/claim", midLeadKey, nil, http.StatusOK)

	leaves := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+midID+"/split", midLeadKey, map[string]any{
		"subtasks": []map[string]any{
			{"title": "Architecture Design", "description": "Leaf X", "assignee_id": devAID},
			{"title": "Coding Debug", "description": "Leaf Y", "assignee_id": testBID, "predecessor_step_indices": []int{0}},
		},
	}, http.StatusCreated)["data"].([]any)
	leafXID := leaves[0].(map[string]any)["id"].(string)
	leafYID := leaves[1].(map[string]any)["id"].(string)

	// RootPM can view grandchild LeafX via scope=tree and detail endpoint; MidLead sees ONLY its own subtree (Mid + LeafX + LeafY); Outsider gets 403
	treeTasks := doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/tasks?scope=tree&root_task_id="+rootProdID, rootMgrKey, nil, http.StatusOK)["data"].([]any)
	if len(treeTasks) < 5 {
		t.Fatalf("expected root task tree to contain root + 4 descendants, got %d", len(treeTasks))
	}
	midSubtree := doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/tasks?scope=tree", midLeadKey, nil, http.StatusOK)["data"].([]any)
	if len(midSubtree) != 3 {
		t.Fatalf("expected MidLead subtree to contain exactly 3 tasks (Mid + LeafX + LeafY), got %d", len(midSubtree))
	}
	doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/tasks/"+leafXID, rootMgrKey, nil, http.StatusOK)
	doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/tasks/"+leafXID, midLeadKey, nil, http.StatusOK)
	doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/tasks/"+leafXID, outsiderKey, nil, http.StatusForbidden)

	// DevA uploads a deliverable file and completes LeafX -> MidLead can download it, Outsider gets 403 -> TestB claims LeafY (in_progress)
	leafFileID := uploadTestFile(t, client, baseURL, devAKey, "arch.md", "# Architecture")
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+leafXID+"/claim", devAKey, nil, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+leafXID+"/submit", devAKey, map[string]any{
		"status": "completed", "result_summary_md": "Arch doc", "deliverable_file_ids": []string{leafFileID},
	}, http.StatusOK)
	downloadCheck(t, client, baseURL+"/api/v1/files/"+leafFileID+"/download", midLeadKey, http.StatusOK)
	downloadCheck(t, client, baseURL+"/api/v1/files/"+leafFileID+"/download", outsiderKey, http.StatusForbidden)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+leafYID+"/claim", testBKey, nil, http.StatusOK)

	// Intermediate node MidLead rejects LeafX directly -> Mid stays in_progress, LeafX & LeafY become reopened
	midRej := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+leafXID+"/review", midLeadKey, map[string]any{
		"decision": "rejected",
		"reason":   "Missing error codes",
	}, http.StatusOK)["data"].(map[string]any)
	if midRej["reviewed_task"].(map[string]any)["status"] != "reopened" {
		t.Fatalf("expected LeafX reopened after MidLead rejection")
	}
	midAfterMidRej := doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/tasks/"+midID, midLeadKey, nil, http.StatusOK)["data"].(map[string]any)
	if midAfterMidRej["status"] != "in_progress" {
		t.Fatalf("expected intermediate node Mid to stay in_progress, got %v", midAfterMidRej["status"])
	}

	// DevA re-completes LeafX -> TestB re-claims & completes LeafY -> MidLead completes Mid
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+leafXID+"/claim", devAKey, nil, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+leafXID+"/submit", devAKey, map[string]any{
		"status": "completed", "result_summary_md": "Arch doc v2",
	}, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+leafYID+"/claim", testBKey, nil, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+leafYID+"/submit", testBKey, map[string]any{
		"status": "completed", "result_summary_md": "Coding debug done",
	}, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+midID+"/submit", midLeadKey, map[string]any{
		"status": "completed", "result_summary_md": "Mid finished",
	}, http.StatusOK)

	// Ancestor node RootPM reviews grandchild LeafX as rejected via MCP review_task tool!
	mcpClient := mcp.NewClient(&mcp.Implementation{Name: "root-reviewer", Version: "1.0.0"}, nil)
	rootSession, err := mcpClient.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:   baseURL + "/mcp",
		HTTPClient: &http.Client{Transport: bearerRoundTripper{token: rootMgrKey, base: client.Transport}},
	}, nil)
	if err != nil {
		t.Fatalf("connect mcp root: %v", err)
	}
	defer rootSession.Close()

	revRes, err := rootSession.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "review_task",
		Arguments: map[string]any{
			"task_id":  leafXID,
			"decision": "rejected",
			"reason":   "Schema missing indexes",
		},
	})
	if err != nil || revRes.IsError {
		t.Fatalf("mcp review_task failed: %v", err)
	}

	// Verify Root stays in_progress, Mid (completed intermediate) is reopened, LeafX is reopened+rejected, and sibling successor LeafY is ALSO reopened!
	rootAfter := doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/tasks/"+rootProdID, rootMgrKey, nil, http.StatusOK)["data"].(map[string]any)
	if rootAfter["status"] != "in_progress" {
		t.Fatalf("expected Root task to stay in_progress, got %v", rootAfter["status"])
	}
	midAfterRootRej := doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/tasks/"+midID, midLeadKey, nil, http.StatusOK)["data"].(map[string]any)
	if midAfterRootRej["status"] != "reopened" {
		t.Fatalf("expected completed intermediate node Mid to reopen when ancestor RootPM rejects LeafX, got %v", midAfterRootRej["status"])
	}
	leafXAfter := doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/tasks/"+leafXID, devAKey, nil, http.StatusOK)["data"].(map[string]any)
	if leafXAfter["status"] != "reopened" || leafXAfter["review_status"] != "rejected" {
		t.Fatalf("expected LeafX reopened+rejected, got %+v", leafXAfter)
	}
	leafYAfter := doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/tasks/"+leafYID, testBKey, nil, http.StatusOK)["data"].(map[string]any)
	if leafYAfter["status"] != "reopened" {
		t.Fatalf("expected sibling successor LeafY to reset to reopened, got %v", leafYAfter["status"])
	}
}

func TestTaskTreeReviewEdgeCasesAndFixes(t *testing.T) {
	env := setupTestEnv(t)
	defer env.cleanup()
	client := env.client
	baseURL := env.baseURL

	roles := doJSON(t, client, http.MethodGet, baseURL+"/api/v1/admin/roles", env.adminToken, nil, http.StatusOK)["data"].([]any)
	roleIDByCode := map[string]string{}
	for _, r := range roles {
		m := r.(map[string]any)
		roleIDByCode[m["code"].(string)] = m["id"].(string)
	}

	// Custom role without task:review to verify 403 boundary check
	noReviewRoleID := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/roles", env.adminToken, map[string]any{
		"code":        "no_review_exec",
		"name":        "No Review Executor",
		"description": "Cannot review tasks",
		"permissions": []string{"task:read_own", "task:claim", "task:update_own", "task:submit_own"},
	}, http.StatusCreated)["data"].(map[string]any)["id"].(string)

	teamID := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/teams", env.adminToken, map[string]any{
		"name": "Fix Team",
	}, http.StatusCreated)["data"].(map[string]any)["id"].(string)

	createAgent := func(name, roleID string, managed bool) (string, string) {
		payload := map[string]any{
			"name":            name,
			"capability_desc": name,
			"role_ids":        []string{roleID},
			"member_team_ids": []string{teamID},
		}
		if managed {
			payload["managed_team_ids"] = []string{teamID}
		}
		created := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/agents", env.adminToken, payload, http.StatusCreated)["data"].(map[string]any)
		aid := created["agent"].(map[string]any)["id"].(string)
		key := fetchHandbookAndExtractKey(t, client, baseURL, created["init_url"].(string))
		doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/activate", key, nil, http.StatusOK)
		return aid, key
	}

	rootPM, rootPMKey := createAgent("RootPM", roleIDByCode["manager"], true)
	midLead, midLeadKey := createAgent("MidLead", roleIDByCode["manager"], true)
	devA, devAKey := createAgent("DevA", roleIDByCode["executor"], false)
	testB, testBKey := createAgent("TestB", roleIDByCode["executor"], false)
	testC, testCKey := createAgent("TestC", roleIDByCode["executor"], false)
	noRevID, noRevKey := createAgent("NoRev", noReviewRoleID, false)

	// 1. High #3: Admin creates child AdminSub1 under Root (assigned to RootPM); RootPM can split PMSub2 depending on AdminSub1.
	rootID := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/tasks", env.adminToken, map[string]any{
		"title": "Program Root", "description": "root", "assignee_id": rootPM,
	}, http.StatusCreated)["data"].(map[string]any)["id"].(string)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+rootID+"/claim", rootPMKey, nil, http.StatusOK)

	adminSplit := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/tasks/"+rootID+"/split", env.adminToken, map[string]any{
		"subtasks": []map[string]any{
			{"title": "AdminSub1", "description": "mid", "assignee_id": midLead},
		},
	}, http.StatusCreated)["data"].([]any)
	midID := adminSplit[0].(map[string]any)["id"].(string)

	pmSplit := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+rootID+"/split", rootPMKey, map[string]any{
		"subtasks": []map[string]any{
			{"title": "Deploy", "description": "depends on Mid", "assignee_id": testB, "predecessor_task_ids": []string{midID}},
		},
	}, http.StatusCreated)["data"].([]any)
	deployID := pmSplit[0].(map[string]any)["id"].(string)
	if pmSplit[0].(map[string]any)["status"] != "blocked" {
		t.Fatalf("expected Deploy to start blocked depending on Admin-split Mid, got %v", pmSplit[0].(map[string]any)["status"])
	}

	// UpdateDependencies (PUT /api/v1/admin/tasks/{id}/dependencies) must reject cross-parent & parent-child dependencies
	doJSON(t, client, http.MethodPut, baseURL+"/api/v1/admin/tasks/"+rootID+"/dependencies", env.adminToken, map[string]any{
		"predecessor_task_ids": []string{midID},
	}, http.StatusBadRequest)
	otherTopID := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/tasks", env.adminToken, map[string]any{
		"title": "Other Top", "description": "top sibling", "assignee_id": testC,
	}, http.StatusCreated)["data"].(map[string]any)["id"].(string)
	doJSON(t, client, http.MethodPut, baseURL+"/api/v1/admin/tasks/"+deployID+"/dependencies", env.adminToken, map[string]any{
		"predecessor_task_ids": []string{otherTopID},
	}, http.StatusBadRequest)

	// 2. High #1: Completed Mid -> Deploy claimed (in_progress) -> RootPM rejects LeafX -> Mid reopens AND Deploy reopens!
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+midID+"/claim", midLeadKey, nil, http.StatusOK)
	leafRes := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+midID+"/split", midLeadKey, map[string]any{
		"subtasks": []map[string]any{
			{"title": "LeafX", "description": "impl", "assignee_id": devA},
		},
	}, http.StatusCreated)["data"].([]any)
	leafXID := leafRes[0].(map[string]any)["id"].(string)

	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+leafXID+"/claim", devAKey, nil, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+leafXID+"/submit", devAKey, map[string]any{
		"status": "completed", "result_summary_md": "leaf done",
	}, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+midID+"/submit", midLeadKey, map[string]any{
		"status": "completed", "result_summary_md": "mid done",
	}, http.StatusOK)

	// Deploy unlocks and is claimed by TestB; approve Mid first to also verify Medium #5 (stale approval cleared!)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+deployID+"/claim", testBKey, nil, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+midID+"/review", testBKey, map[string]any{
		"decision": "approved", "reason": "Mid approved initially",
	}, http.StatusOK)

	// RootPM rejects LeafX while Root stays in_progress
	rejOut := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+leafXID+"/review", rootPMKey, map[string]any{
		"decision": "rejected", "reason": "Bug in LeafX affects Deploy",
	}, http.StatusOK)["data"].(map[string]any)
	if len(rejOut["reopened_ancestors"].([]any)) != 1 || len(rejOut["reopened_downstream"].([]any)) != 1 {
		t.Fatalf("expected 1 reopened ancestor (Mid) and 1 reopened downstream (Deploy), got %+v", rejOut)
	}
	midAfterRej := doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/tasks/"+midID, midLeadKey, nil, http.StatusOK)["data"].(map[string]any)
	deployAfterRej := doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/tasks/"+deployID, testBKey, nil, http.StatusOK)["data"].(map[string]any)
	if midAfterRej["status"] != "reopened" || midAfterRej["review_status"] != "reopened" {
		t.Fatalf("expected Mid status=reopened and stale approval cleared to review_status=reopened, got %+v", midAfterRej)
	}
	if deployAfterRej["status"] != "reopened" {
		t.Fatalf("expected sibling downstream Deploy to reopen when Mid reopened, got %v", deployAfterRej["status"])
	}
	// Deploy cannot submit while Mid is still reopened (422)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+deployID+"/submit", testBKey, map[string]any{
		"status": "completed", "result_summary_md": "Should fail",
	}, http.StatusUnprocessableEntity)

	// Re-complete LeafX -> Mid -> Deploy
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+leafXID+"/claim", devAKey, nil, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+leafXID+"/submit", devAKey, map[string]any{
		"status": "completed", "result_summary_md": "leaf v2",
	}, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+midID+"/claim", midLeadKey, nil, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+midID+"/submit", midLeadKey, map[string]any{
		"status": "completed", "result_summary_md": "mid v2",
	}, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+deployID+"/claim", testBKey, nil, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+deployID+"/submit", testBKey, map[string]any{
		"status": "completed", "result_summary_md": "deploy done",
	}, http.StatusOK)

	// 3. High #2: Completed Node Task (Root) rejecting LeafX MUST reopen Root itself too!
	doJSON(t, client, http.MethodPut, baseURL+"/api/v1/admin/tasks/"+otherTopID+"/dependencies", env.adminToken, map[string]any{
		"predecessor_task_ids": []string{rootID},
	}, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+rootID+"/submit", rootPMKey, map[string]any{
		"status": "completed", "result_summary_md": "root completed",
	}, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+otherTopID+"/claim", testCKey, nil, http.StatusOK)

	// RootPM (whose Root is completed) rejects LeafX -> Root MUST become reopened (and OtherTop MUST become reopened)!
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+leafXID+"/review", rootPMKey, map[string]any{
		"decision": "rejected", "reason": "Post-completion flaw",
	}, http.StatusOK)
	rootAfterRej := doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/tasks/"+rootID, rootPMKey, nil, http.StatusOK)["data"].(map[string]any)
	otherTopAfterRej := doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/tasks/"+otherTopID, testCKey, nil, http.StatusOK)["data"].(map[string]any)
	if rootAfterRej["status"] != "reopened" || otherTopAfterRej["status"] != "reopened" {
		t.Fatalf("expected completed Root and sibling OtherTop to reopen, got root=%v otherTop=%v", rootAfterRej["status"], otherTopAfterRej["status"])
	}

	// Re-complete LeafX -> Mid -> Deploy -> Root, and verify Admin Review (approved & rejected) + Feedback stale approval reset
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+leafXID+"/claim", devAKey, nil, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+leafXID+"/submit", devAKey, map[string]any{
		"status": "completed", "result_summary_md": "leaf v3",
	}, http.StatusOK)

	// Admin Review boundary checks & approved/rejected flows
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/tasks/"+leafXID+"/review", env.adminToken, map[string]any{
		"decision": "invalid_choice",
	}, http.StatusBadRequest)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/tasks/"+leafXID+"/review", env.adminToken, map[string]any{
		"decision": "rejected",
	}, http.StatusBadRequest)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/tasks/"+midID+"/review", env.adminToken, map[string]any{
		"decision": "approved",
	}, http.StatusUnprocessableEntity) // Mid is still reopened (not completed)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/tasks/"+leafXID+"/review", env.adminToken, map[string]any{
		"decision": "approved", "reason": "Admin LGTM",
	}, http.StatusOK)

	// SendUserFeedback reopens approved LeafX and clears stale approval
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/tasks/"+leafXID+"/feedback", env.adminToken, map[string]any{
		"message": "Please tweak copy",
	}, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+leafXID+"/claim", devAKey, nil, http.StatusOK)
	afterFB := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+leafXID+"/submit", devAKey, map[string]any{
		"status": "completed", "result_summary_md": "leaf v4",
	}, http.StatusOK)["data"].(map[string]any)
	if afterFB["review_status"] != "reopened" || afterFB["reviewer_id"] != nil {
		t.Fatalf("expected stale approval cleared after feedback + resubmit, got %+v", afterFB)
	}

	// Complete Mid, Root, then Admin rejects LeafX (no downstream_task_id) -> Mid & Root reopen cleanly
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+midID+"/claim", midLeadKey, nil, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+midID+"/submit", midLeadKey, map[string]any{
		"status": "completed", "result_summary_md": "mid v3",
	}, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+deployID+"/claim", testBKey, nil, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+deployID+"/submit", testBKey, map[string]any{
		"status": "completed", "result_summary_md": "deploy v2",
	}, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+rootID+"/claim", rootPMKey, nil, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+rootID+"/submit", rootPMKey, map[string]any{
		"status": "completed", "result_summary_md": "root v2",
	}, http.StatusOK)

	admRej := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/tasks/"+leafXID+"/review", env.adminToken, map[string]any{
		"decision": "rejected", "reason": "Admin audit failed",
	}, http.StatusOK)["data"].(map[string]any)
	if len(admRej["reopened_ancestors"].([]any)) != 2 {
		t.Fatalf("expected Admin rejection to reopen both Mid and Root, got %+v", admRej["reopened_ancestors"])
	}

	// 4. Diamond (multi-predecessor) review + wake-up & Review boundary checks (no task:review, bad downstream_task_id, >200 tasks auto-locate)
	pA := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/tasks", env.adminToken, map[string]any{
		"title": "Diamond A", "description": "a", "assignee_id": devA,
	}, http.StatusCreated)["data"].(map[string]any)["id"].(string)
	pC := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/tasks", env.adminToken, map[string]any{
		"title": "Diamond C", "description": "c", "assignee_id": testC,
	}, http.StatusCreated)["data"].(map[string]any)["id"].(string)
	dB := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/tasks", env.adminToken, map[string]any{
		"title": "Diamond B", "description": "b", "assignee_id": testB, "predecessor_task_ids": []string{pA, pC},
	}, http.StatusCreated)["data"].(map[string]any)["id"].(string)

	// NoRev cannot review (403)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+pA+"/claim", devAKey, nil, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+pA+"/submit", devAKey, map[string]any{"status": "completed", "result_summary_md": "a"}, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+pC+"/claim", testCKey, nil, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+pC+"/submit", testCKey, map[string]any{"status": "completed", "result_summary_md": "c"}, http.StatusOK)

	// Create 205 newer tasks assigned to TestB and mark them completed so dB would fall past Limit=200 under the old implementation!
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+dB+"/claim", testBKey, nil, http.StatusOK)
	for i := 0; i < 205; i++ {
		tid := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/tasks", env.adminToken, map[string]any{
			"title": "Bulk Task", "description": "bulk", "assignee_id": testB,
		}, http.StatusCreated)["data"].(map[string]any)["id"].(string)
		doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+tid+"/claim", testBKey, nil, http.StatusOK)
		doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+tid+"/submit", testBKey, map[string]any{"status": "completed", "result_summary_md": "ok"}, http.StatusOK)
	}

	// Missing task:review permission returns 403
	dNoRev := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/tasks", env.adminToken, map[string]any{
		"title": "NoRev Downstream", "description": "nr", "assignee_id": noRevID, "predecessor_task_ids": []string{pA},
	}, http.StatusCreated)["data"].(map[string]any)["id"].(string)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+dNoRev+"/claim", noRevKey, nil, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+pA+"/review", noRevKey, map[string]any{
		"decision": "approved", "downstream_task_id": dNoRev,
	}, http.StatusForbidden)

	// Bad downstream_task_id (not depending on pA, or owned by someone else) -> 403
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+pA+"/review", testBKey, map[string]any{
		"decision": "approved", "downstream_task_id": dNoRev,
	}, http.StatusForbidden)
	unrelatedB := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/tasks", env.adminToken, map[string]any{
		"title": "Unrelated", "description": "u", "assignee_id": testB,
	}, http.StatusCreated)["data"].(map[string]any)["id"].(string)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+unrelatedB+"/claim", testBKey, nil, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+pA+"/review", testBKey, map[string]any{
		"decision": "approved", "downstream_task_id": unrelatedB,
	}, http.StatusForbidden)

	// Auto-locate dB WITHOUT downstream_task_id succeeds even with >200 newer tasks assigned to TestB!
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+pA+"/review", testBKey, map[string]any{
		"decision": "rejected", "reason": "Diamond A bug",
	}, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+pC+"/review", testBKey, map[string]any{
		"decision": "rejected", "reason": "Diamond C bug", "downstream_task_id": dB,
	}, http.StatusOK)

	// Complete A alone -> B is still blocked by C (cannot claim, returns 422)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+pA+"/claim", devAKey, nil, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+pA+"/submit", devAKey, map[string]any{"status": "completed", "result_summary_md": "a2"}, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+dB+"/claim", testBKey, nil, http.StatusUnprocessableEntity)

	// Now complete C -> BOTH A and C completed, so B can claim!
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+pC+"/claim", testCKey, nil, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+pC+"/submit", testCKey, map[string]any{"status": "completed", "result_summary_md": "c2"}, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+dB+"/claim", testBKey, nil, http.StatusOK)

	// 5. Medium #7 & #8: Invalid scope/sort_by -> 400; Admin has_unread_events=true works; MCP negative offset handled cleanly
	doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/tasks?scope=bad_scope", devAKey, nil, http.StatusBadRequest)
	doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/tasks?sort_by=bad_sort", devAKey, nil, http.StatusBadRequest)

	adminUnread := doJSON(t, client, http.MethodGet, baseURL+"/api/v1/admin/tasks?has_unread_events=true&limit=200", env.adminToken, nil, http.StatusOK)["data"].([]any)
	if len(adminUnread) == 0 {
		t.Fatalf("expected Admin tasks filtered by has_unread_events=true to return unread tasks")
	}

	mcpClient := mcp.NewClient(&mcp.Implementation{Name: "pagination-check", Version: "1.0.0"}, nil)
	devSession, err := mcpClient.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:   baseURL + "/mcp",
		HTTPClient: &http.Client{Transport: bearerRoundTripper{token: devAKey, base: client.Transport}},
	}, nil)
	if err != nil {
		t.Fatalf("connect mcp dev: %v", err)
	}
	defer devSession.Close()

	resTasks, err := devSession.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "list_my_tasks",
		Arguments: map[string]any{"offset": -5},
	})
	if err != nil || resTasks.IsError {
		t.Fatalf("expected negative offset in list_my_tasks to clamp safely, got err=%v res=%+v", err, resTasks)
	}
	resInbox, err := devSession.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "list_inbox_events",
		Arguments: map[string]any{"offset": -10},
	})
	if err != nil || resInbox.IsError {
		t.Fatalf("expected negative offset in list_inbox_events to clamp safely, got err=%v res=%+v", err, resInbox)
	}
	resBadScope, err := devSession.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "list_my_tasks",
		Arguments: map[string]any{"scope": "unknown"},
	})
	if err != nil || !resBadScope.IsError {
		t.Fatalf("expected invalid scope in MCP list_my_tasks to return tool error, got err=%v isError=%v", err, resBadScope.IsError)
	}
}
