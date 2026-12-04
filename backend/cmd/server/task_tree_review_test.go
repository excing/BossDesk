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
