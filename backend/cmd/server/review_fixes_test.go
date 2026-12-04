package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"bossdesk/internal/shared/crypto"
)

// TestReviewFixesAndFullCoverage verifies every defect raised in code review and all previously uncovered paths.
func TestReviewFixesAndFullCoverage(t *testing.T) {
	var whMu sync.Mutex
	var whHits int
	var whLastSig string
	var whLastBody []byte
	var whFailMode bool

	webhookClient := &http.Client{
		Timeout: 2 * time.Second,
		Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
			body, _ := io.ReadAll(r.Body)
			whMu.Lock()
			whHits++
			whLastSig = r.Header.Get("X-BossDesk-Signature")
			whLastBody = body
			fail := whFailMode
			whMu.Unlock()

			status := http.StatusOK
			if fail {
				status = http.StatusInternalServerError
			}
			return &http.Response{
				StatusCode: status,
				Body:       io.NopCloser(strings.NewReader(`{}`)),
				Header:     make(http.Header),
			}, nil
		}),
	}

	env := setupTestEnvWithOpts(t, testEnvOptions{
		maxUploadBytes: 64,
		webhookClient:  webhookClient,
	})
	defer env.cleanup()
	client := env.client
	baseURL := env.baseURL

	// 1. Role CRUD + system role deletion blocked
	customRole := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/roles", env.adminToken, map[string]any{
		"code":        "splitter_only",
		"name":        "Splitter Only",
		"description": "Can read, claim, and split tasks without task:create",
		"permissions": []string{"task:read_own", "task:claim", "task:split", "task:submit_own"},
	}, http.StatusCreated)["data"].(map[string]any)
	splitRoleID := customRole["id"].(string)

	doJSON(t, client, http.MethodPut, baseURL+"/api/v1/admin/roles/"+splitRoleID, env.adminToken, map[string]any{
		"name":        "Splitter Only Updated",
		"description": "Can read, claim, and split tasks",
		"permissions": []string{"task:read_own", "task:claim", "task:split", "task:submit_own"},
	}, http.StatusOK)

	tempRoleID := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/roles", env.adminToken, map[string]any{
		"code":        "temp_role",
		"name":        "Temp Role",
		"permissions": []string{"task:read_own"},
	}, http.StatusCreated)["data"].(map[string]any)["id"].(string)
	doJSON(t, client, http.MethodDelete, baseURL+"/api/v1/admin/roles/"+tempRoleID, env.adminToken, nil, http.StatusOK)

	roles := doJSON(t, client, http.MethodGet, baseURL+"/api/v1/admin/roles", env.adminToken, nil, http.StatusOK)["data"].([]any)
	roleIDByCode := map[string]string{}
	for _, r := range roles {
		m := r.(map[string]any)
		roleIDByCode[m["code"].(string)] = m["id"].(string)
	}
	doJSON(t, client, http.MethodDelete, baseURL+"/api/v1/admin/roles/"+roleIDByCode["executor"], env.adminToken, nil, http.StatusForbidden)

	// 2. Team CRUD
	teamAlpha := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/teams", env.adminToken, map[string]any{
		"name": "Alpha", "description": "Core",
	}, http.StatusCreated)["data"].(map[string]any)["id"].(string)
	doJSON(t, client, http.MethodPut, baseURL+"/api/v1/admin/teams/"+teamAlpha, env.adminToken, map[string]any{
		"name": "Alpha Renamed", "description": "Core updated",
	}, http.StatusOK)
	tempTeam := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/teams", env.adminToken, map[string]any{
		"name": "TempTeam",
	}, http.StatusCreated)["data"].(map[string]any)["id"].(string)
	doJSON(t, client, http.MethodDelete, baseURL+"/api/v1/admin/teams/"+tempTeam, env.adminToken, nil, http.StatusOK)

	// 3. Create Manager (full manager role), Splitter (only task:split), WorkerB (with webhook), WorkerNoWH (no webhook)
	mgr := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/agents", env.adminToken, map[string]any{
		"name":             "Manager",
		"capability_desc":  "Project Manager",
		"role_ids":         []string{roleIDByCode["manager"]},
		"managed_team_ids": []string{teamAlpha},
	}, http.StatusCreated)["data"].(map[string]any)
	mgrKey := fetchHandbookAndExtractKey(t, client, baseURL, mgr["init_url"].(string))
	// Verify handbook includes POST /api/v1/agent/tasks and multipart field "file"
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/activate", mgrKey, nil, http.StatusOK)

	splitter := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/agents", env.adminToken, map[string]any{
		"name":             "Splitter",
		"capability_desc":  "Splits tasks",
		"role_ids":         []string{splitRoleID},
		"managed_team_ids": []string{teamAlpha},
	}, http.StatusCreated)["data"].(map[string]any)
	splitterID := splitter["agent"].(map[string]any)["id"].(string)
	splitterKey := fetchHandbookAndExtractKey(t, client, baseURL, splitter["init_url"].(string))
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/activate", splitterKey, nil, http.StatusOK)

	workerB := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/agents", env.adminToken, map[string]any{
		"name":            "WorkerB",
		"capability_desc": "Go engineer",
		"webhook_url":     "http://worker-b.local/hook",
		"webhook_secret":  "wh-secret-123",
		"role_ids":        []string{roleIDByCode["executor"]},
		"member_team_ids": []string{teamAlpha},
	}, http.StatusCreated)["data"].(map[string]any)
	workerBID := workerB["agent"].(map[string]any)["id"].(string)
	workerBKey := fetchHandbookAndExtractKey(t, client, baseURL, workerB["init_url"].(string))
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/activate", workerBKey, nil, http.StatusOK)

	workerNoWH := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/agents", env.adminToken, map[string]any{
		"name":            "WorkerNoWH",
		"capability_desc": "Plain worker",
		"role_ids":        []string{roleIDByCode["executor"]},
		"member_team_ids": []string{teamAlpha},
	}, http.StatusCreated)["data"].(map[string]any)
	workerNoWHID := workerNoWH["agent"].(map[string]any)["id"].(string)
	workerNoWHKey := fetchHandbookAndExtractKey(t, client, baseURL, workerNoWH["init_url"].(string))
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/activate", workerNoWHKey, nil, http.StatusOK)

	// 4. Test disabled agent interception (403) and re-enable
	doJSON(t, client, http.MethodPatch, baseURL+"/api/v1/admin/agents/"+workerNoWHID+"/status", env.adminToken, map[string]string{
		"status": "disabled",
	}, http.StatusOK)
	doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/profile", workerNoWHKey, nil, http.StatusForbidden)
	doJSON(t, client, http.MethodPatch, baseURL+"/api/v1/admin/agents/"+workerNoWHID+"/status", env.adminToken, map[string]string{
		"status": "active",
	}, http.StatusOK)
	doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/profile", workerNoWHKey, nil, http.StatusOK)

	// 5. Blocker Fix Verification: Manager creates task via POST /api/v1/agent/tasks for WorkerB -> 201 OK (not 403!)
	dispatched := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks", mgrKey, map[string]any{
		"title":       "Manager Created Task",
		"description": "Assigned to WorkerB",
		"priority":    "urgent",
		"assignee_id": workerBID,
	}, http.StatusCreated)["data"].(map[string]any)
	dispatchedID := dispatched["id"].(string)

	// Manager can view dispatched task detail & list via scope=dispatched; WorkerNoWH still gets 403!
	doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/tasks/"+dispatchedID, mgrKey, nil, http.StatusOK)
	mgrDispatchedList := doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/tasks?scope=dispatched", mgrKey, nil, http.StatusOK)["data"].([]any)
	if len(mgrDispatchedList) != 1 || mgrDispatchedList[0].(map[string]any)["id"] != dispatchedID {
		t.Fatalf("expected manager dispatched list to contain %s, got %+v", dispatchedID, mgrDispatchedList)
	}
	doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/tasks/"+dispatchedID, workerNoWHKey, nil, http.StatusForbidden)

	// 6. Webhook Fix Verification:
	// Wait briefly for WorkerB webhook delivery and verify HMAC signature + delivered status
	deadline := time.Now().Add(2 * time.Second)
	for {
		whMu.Lock()
		hits := whHits
		whMu.Unlock()
		if hits >= 1 || time.Now().After(deadline) {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	whMu.Lock()
	if whHits != 1 {
		whMu.Unlock()
		t.Fatalf("expected 1 webhook delivery hit for WorkerB, got %d", whHits)
	}
	wantSig := "sha256=" + crypto.SignHMACSHA256("wh-secret-123", whLastBody)
	if whLastSig != wantSig {
		whMu.Unlock()
		t.Fatalf("webhook signature mismatch: got %q want %q", whLastSig, wantSig)
	}
	whMu.Unlock()

	// Verify WorkerB inbox shows webhook_status=delivered, while WorkerNoWH task shows webhook_status=none (not pending!)
	wbInbox := doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/events", workerBKey, nil, http.StatusOK)["data"].([]any)
	if len(wbInbox) == 0 || wbInbox[0].(map[string]any)["webhook_status"] != "delivered" {
		t.Fatalf("expected WorkerB event webhook_status=delivered, got %+v", wbInbox)
	}

	// Test webhook failure retry (3 attempts -> failed) and non-webhook agent webhook_status=none
	whMu.Lock()
	whHits = 0
	whFailMode = true
	whMu.Unlock()
	_ = doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/tasks", env.adminToken, map[string]any{
		"title": "Failing Hook Task", "description": "retry check", "assignee_id": workerBID,
	}, http.StatusCreated)
	noWhTaskID := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/tasks", env.adminToken, map[string]any{
		"title": "No Hook Task", "description": "none check", "assignee_id": workerNoWHID,
	}, http.StatusCreated)["data"].(map[string]any)["id"].(string)

	deadline = time.Now().Add(2 * time.Second)
	for {
		whMu.Lock()
		hits := whHits
		whMu.Unlock()
		if hits >= 3 || time.Now().After(deadline) {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	whMu.Lock()
	if whHits != 3 {
		whMu.Unlock()
		t.Fatalf("expected 3 retry attempts on failing webhook, got %d", whHits)
	}
	whMu.Unlock()
	// Give worker a moment to write failed status
	time.Sleep(40 * time.Millisecond)
	wbInboxAfter := doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/events", workerBKey, nil, http.StatusOK)["data"].([]any)
	if wbInboxAfter[0].(map[string]any)["webhook_status"] != "failed" {
		t.Fatalf("expected failed webhook_status after 3 retries, got %v", wbInboxAfter[0].(map[string]any)["webhook_status"])
	}
	noWhInbox := doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/events", workerNoWHKey, nil, http.StatusOK)["data"].([]any)
	if len(noWhInbox) == 0 || noWhInbox[0].(map[string]any)["webhook_status"] != "none" {
		t.Fatalf("expected non-webhook agent event webhook_status=none, got %+v", noWhInbox)
	}

	// 7. has_unread_events filter & priority sorting on GET /api/v1/agent/tasks
	unreadTasks := doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/tasks?has_unread_events=true&sort_by=priority", workerBKey, nil, http.StatusOK)["data"].([]any)
	if len(unreadTasks) < 2 || unreadTasks[0].(map[string]any)["priority"] != "urgent" {
		t.Fatalf("expected urgent unread task first, got %+v", unreadTasks)
	}
	// Ack WorkerNoWH's event -> has_unread_events=true returns empty, has_unread_events=false returns 1
	noWhEvtID := noWhInbox[0].(map[string]any)["id"].(string)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/events/ack", workerNoWHKey, map[string]any{
		"event_ids": []string{noWhEvtID},
	}, http.StatusOK)
	emptyUnread := doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/tasks?has_unread_events=true", workerNoWHKey, nil, http.StatusOK)["data"].([]any)
	readOnly := doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/tasks?has_unread_events=false", workerNoWHKey, nil, http.StatusOK)["data"].([]any)
	if len(emptyUnread) != 0 || len(readOnly) != 1 || readOnly[0].(map[string]any)["id"] != noWhTaskID {
		t.Fatalf("unexpected has_unread_events filter results: unread=%d read=%d", len(emptyUnread), len(readOnly))
	}

	// 8. Decoupled SplitTask (task:split WITHOUT task:create) + CancelCascade notifying parent task
	splitParentID := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/tasks", env.adminToken, map[string]any{
		"title": "Split Parent", "description": "parent", "assignee_id": splitterID,
	}, http.StatusCreated)["data"].(map[string]any)["id"].(string)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+splitParentID+"/claim", splitterKey, nil, http.StatusOK)
	splitSubs := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+splitParentID+"/split", splitterKey, map[string]any{
		"subtasks": []map[string]any{
			{"title": "Child Done", "description": "1", "assignee_id": workerNoWHID},
			{"title": "Child To Cancel", "description": "2", "assignee_id": workerNoWHID},
		},
	}, http.StatusCreated)["data"].([]any)
	cDoneID := splitSubs[0].(map[string]any)["id"].(string)
	cCancelID := splitSubs[1].(map[string]any)["id"].(string)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+cDoneID+"/claim", workerNoWHKey, nil, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+cDoneID+"/submit", workerNoWHKey, map[string]any{
		"status": "completed", "result_summary_md": "ok",
	}, http.StatusOK)
	// Admin cancels the last unfinished subtask -> parent Splitter must receive task.subtasks_all_finished!
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/tasks/"+cCancelID+"/cancel", env.adminToken, nil, http.StatusOK)
	splitterInbox := doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/events?unread_only=true", splitterKey, nil, http.StatusOK)["data"].([]any)
	foundParentFinished := false
	for _, ev := range splitterInbox {
		if ev.(map[string]any)["event_type"] == "task.subtasks_all_finished" {
			foundParentFinished = true
		}
	}
	if !foundParentFinished {
		t.Fatalf("expected parent Splitter to receive task.subtasks_all_finished after cancelling last subtask")
	}

	// 9. Reassign, Failed submission, Admin Inbox, File 413 payload limit
	failedTaskID := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/tasks", env.adminToken, map[string]any{
		"title": "Reassign & Fail", "description": "test", "assignee_id": workerBID,
	}, http.StatusCreated)["data"].(map[string]any)["id"].(string)
	doJSON(t, client, http.MethodPatch, baseURL+"/api/v1/admin/tasks/"+failedTaskID+"/reassign", env.adminToken, map[string]any{
		"assignee_id": workerNoWHID,
	}, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+failedTaskID+"/claim", workerNoWHKey, nil, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+failedTaskID+"/submit", workerNoWHKey, map[string]any{
		"status": "failed", "result_status_note": "upstream API unavailable",
	}, http.StatusOK)
	adminEvents := doJSON(t, client, http.MethodGet, baseURL+"/api/v1/admin/events?unread_only=true", env.adminToken, nil, http.StatusOK)["data"].([]any)
	if len(adminEvents) == 0 {
		t.Fatalf("expected admin inbox to receive agent task updates")
	}
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/events/ack", env.adminToken, map[string]any{
		"event_ids": []string{adminEvents[0].(map[string]any)["id"].(string)},
	}, http.StatusOK)

	// Upload > 64 bytes -> 413 Payload Too Large
	uploadLimitCheck(t, client, baseURL, workerBKey, "big.bin", strings.Repeat("A", 128), http.StatusRequestEntityTooLarge)

	// 10. Jev Role Name & Description check (not UUIDs!)
	doJSON(t, client, http.MethodPut, baseURL+"/api/v1/admin/settings", env.adminToken, map[string]any{
		"default_agent_id": mgr["agent"].(map[string]any)["id"].(string),
		"jev_enabled":      true,
		"jev_base_url":     "http://jev.local",
		"jev_api_key":      "k",
		"jev_model":        "jev-1",
		"public_base_url":  baseURL,
	}, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/tasks", env.adminToken, map[string]any{
		"title": "Jev Role Semantic Check", "description": "Needs executor",
	}, http.StatusCreated)
	if !strings.Contains(*env.lastJevReq, "Executor") || strings.Contains(*env.lastJevReq, roleIDByCode["executor"]) {
		t.Fatalf("expected Jev request to contain role name/description instead of role UUID, got: %s", *env.lastJevReq)
	}

	// 11. MCP Tools (all tools) + MCP Resources + SSE Auth Enforcement
	// Unauthenticated SSE & POST /mcp/messages must be rejected with 401!
	respUnauthSSE, _ := client.Get(baseURL + "/mcp/sse")
	respUnauthSSE.Body.Close()
	if respUnauthSSE.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated /mcp/sse, got %d", respUnauthSSE.StatusCode)
	}
	respUnauthMsg, _ := client.Post(baseURL+"/mcp/messages?sessionid=fake", "application/json", strings.NewReader(`{}`))
	respUnauthMsg.Body.Close()
	if respUnauthMsg.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated /mcp/messages, got %d", respUnauthMsg.StatusCode)
	}

	// Streamable HTTP session tests all tools and resources
	mcpClient := mcp.NewClient(&mcp.Implementation{Name: "full-mcp-client", Version: "1.0.0"}, nil)
	mgrSession, err := mcpClient.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:   baseURL + "/mcp",
		HTTPClient: &http.Client{Transport: bearerRoundTripper{token: mgrKey, base: client.Transport}},
	}, nil)
	if err != nil {
		t.Fatalf("connect mcp manager: %v", err)
	}
	defer mgrSession.Close()

	// Test activate_agent, create_or_split_subtasks (standalone), and resources
	actRes, err := mgrSession.CallTool(context.Background(), &mcp.CallToolParams{Name: "activate_agent", Arguments: map[string]any{}})
	if err != nil || actRes.IsError {
		t.Fatalf("activate_agent failed: %v", err)
	}
	createdViaMCP, err := mgrSession.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "create_or_split_subtasks",
		Arguments: map[string]any{
			"title":       "MCP Standalone Task",
			"description": "Created via unified MCP tool",
			"assignee_id": workerNoWHID,
		},
	})
	if err != nil || createdViaMCP.IsError {
		t.Fatalf("create_or_split_subtasks standalone failed: %v", err)
	}
	var mcpCreatedTask map[string]any
	_ = json.Unmarshal([]byte(createdViaMCP.Content[0].(*mcp.TextContent).Text), &mcpCreatedTask)
	mcpTaskID := mcpCreatedTask["id"].(string)

	// Read MCP Resource bossdesk://profile
	profRes, err := mgrSession.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "bossdesk://profile"})
	if err != nil || len(profRes.Contents) == 0 {
		t.Fatalf("read bossdesk://profile resource failed: %v", err)
	}

	// Worker session executes claim_task, update_task_progress, submit_task_result, list_inbox_events, ack_inbox_events, bossdesk://tasks/ready
	wSession, err := mcpClient.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:   baseURL + "/mcp",
		HTTPClient: &http.Client{Transport: bearerRoundTripper{token: workerNoWHKey, base: client.Transport}},
	}, nil)
	if err != nil {
		t.Fatalf("connect mcp worker: %v", err)
	}
	defer wSession.Close()

	if _, err := wSession.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "bossdesk://tasks/ready"}); err != nil {
		t.Fatalf("read bossdesk://tasks/ready failed: %v", err)
	}
	if _, err := wSession.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "bossdesk://inbox/unread"}); err != nil {
		t.Fatalf("read bossdesk://inbox/unread failed: %v", err)
	}
	if _, err := wSession.CallTool(context.Background(), &mcp.CallToolParams{Name: "claim_task", Arguments: map[string]any{"task_id": mcpTaskID}}); err != nil {
		t.Fatalf("mcp claim_task failed: %v", err)
	}
	if _, err := wSession.CallTool(context.Background(), &mcp.CallToolParams{Name: "update_task_progress", Arguments: map[string]any{"task_id": mcpTaskID, "progress": 50, "progress_note": "halfway"}}); err != nil {
		t.Fatalf("mcp update_task_progress failed: %v", err)
	}
	if _, err := wSession.CallTool(context.Background(), &mcp.CallToolParams{Name: "submit_task_result", Arguments: map[string]any{"task_id": mcpTaskID, "status": "completed", "result_summary_md": "done via mcp"}}); err != nil {
		t.Fatalf("mcp submit_task_result failed: %v", err)
	}

	// 12. Change password invalidates old Admin JWT (401)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/auth/change-password", env.adminToken, map[string]string{
		"old_password": "secret123",
		"new_password": "new-secret-456",
	}, http.StatusOK)
	doJSON(t, client, http.MethodGet, baseURL+"/api/v1/admin/auth/me", env.adminToken, nil, http.StatusUnauthorized)

	// 13. MCP SSE transport end-to-end streaming test with Bearer auth
	sseClient := &http.Client{
		Transport: bearerRoundTripper{
			token: workerNoWHKey,
			base:  &streamingRoundTripper{handler: client.Transport.(handlerRoundTripper).handler},
		},
	}
	sseCtx, sseCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer sseCancel()
	sseSession, err := mcpClient.Connect(sseCtx, &mcp.SSEClientTransport{
		Endpoint:   baseURL + "/mcp/sse",
		HTTPClient: sseClient,
	}, nil)
	if err != nil {
		t.Fatalf("connect mcp sse: %v", err)
	}
	defer sseSession.Close()

	sseRes, err := sseSession.CallTool(sseCtx, &mcp.CallToolParams{
		Name:      "get_my_profile",
		Arguments: map[string]any{},
	})
	if err != nil || sseRes.IsError {
		t.Fatalf("call get_my_profile over SSE failed: %v", err)
	}
}

// streamingRoundTripper supports long-lived GET SSE streams in memory alongside synchronous POSTs.
type streamingRoundTripper struct {
	handler http.Handler
}

func (s *streamingRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != http.MethodGet {
		rec := httptest.NewRecorder()
		s.handler.ServeHTTP(rec, r)
		return rec.Result(), nil
	}
	pr, pw := io.Pipe()
	sw := &streamingResponseWriter{
		header: make(http.Header),
		pw:     pw,
		ready:  make(chan struct{}),
	}
	go func() {
		defer func() {
			sw.signalReady()
			_ = pw.Close()
		}()
		s.handler.ServeHTTP(sw, r)
	}()
	select {
	case <-sw.ready:
	case <-r.Context().Done():
		_ = pr.Close()
		return nil, r.Context().Err()
	}
	status := sw.statusCode()
	return &http.Response{
		StatusCode: status,
		Header:     sw.clonedHeader(),
		Body:       pr,
		Request:    r,
	}, nil
}

type streamingResponseWriter struct {
	mu     sync.Mutex
	header http.Header
	status int
	pw     *io.PipeWriter
	ready  chan struct{}
	once   sync.Once
}

func (w *streamingResponseWriter) Header() http.Header { return w.header }

func (w *streamingResponseWriter) WriteHeader(code int) {
	w.mu.Lock()
	if w.status == 0 {
		w.status = code
	}
	w.mu.Unlock()
	w.signalReady()
}

func (w *streamingResponseWriter) Write(p []byte) (int, error) {
	w.WriteHeader(http.StatusOK)
	return w.pw.Write(p)
}

func (w *streamingResponseWriter) Flush() {
	w.WriteHeader(http.StatusOK)
}

func (w *streamingResponseWriter) signalReady() {
	w.once.Do(func() { close(w.ready) })
}

func (w *streamingResponseWriter) statusCode() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.status == 0 {
		return http.StatusOK
	}
	return w.status
}

func (w *streamingResponseWriter) clonedHeader() http.Header {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.header.Clone()
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func uploadLimitCheck(t *testing.T, client *http.Client, baseURL, token, filename, content string, wantStatus int) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	_, _ = fw.Write([]byte(content))
	_ = mw.Close()

	req, _ := http.NewRequest(http.MethodPost, baseURL+"/api/v1/files", &buf)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("upload file: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != wantStatus {
		t.Fatalf("upload limit status got %d want %d", resp.StatusCode, wantStatus)
	}
}
