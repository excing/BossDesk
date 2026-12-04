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
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	agentapp "bossdesk/internal/features/agent/application"
	agentinfra "bossdesk/internal/features/agent/infrastructure"
	agenthttp "bossdesk/internal/features/agent/interfaces/http"
	authapp "bossdesk/internal/features/auth/application"
	authinfra "bossdesk/internal/features/auth/infrastructure"
	authhttp "bossdesk/internal/features/auth/interfaces/http"
	eventapp "bossdesk/internal/features/event/application"
	eventinfra "bossdesk/internal/features/event/infrastructure"
	eventhttp "bossdesk/internal/features/event/interfaces/http"
	fileapp "bossdesk/internal/features/file/application"
	fileinfra "bossdesk/internal/features/file/infrastructure"
	filehttp "bossdesk/internal/features/file/interfaces/http"
	mcpadapter "bossdesk/internal/features/mcp"
	rbacapp "bossdesk/internal/features/rbac/application"
	rbacinfra "bossdesk/internal/features/rbac/infrastructure"
	rbachttp "bossdesk/internal/features/rbac/interfaces/http"
	settingsapp "bossdesk/internal/features/settings/application"
	settingsinfra "bossdesk/internal/features/settings/infrastructure"
	settingshttp "bossdesk/internal/features/settings/interfaces/http"
	taskapp "bossdesk/internal/features/task/application"
	taskinfra "bossdesk/internal/features/task/infrastructure"
	taskhttp "bossdesk/internal/features/task/interfaces/http"
	teamapp "bossdesk/internal/features/team/application"
	teaminfra "bossdesk/internal/features/team/infrastructure"
	teamhttp "bossdesk/internal/features/team/interfaces/http"
	"bossdesk/internal/shared/config"
	"bossdesk/internal/shared/db"
)

type testEnv struct {
	baseURL    string
	client     *http.Client
	adminToken string
	shouldFail *bool
	lastJevReq *string
	eventRepo  *eventinfra.SQLRepository
	cleanup    func()
}

type testEnvOptions struct {
	maxUploadBytes int64
	webhookClient  *http.Client
}

type handlerRoundTripper struct {
	handler http.Handler
}

func (h handlerRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, r)
	return rec.Result(), nil
}

func setupTestEnv(t *testing.T) *testEnv {
	return setupTestEnvWithOpts(t, testEnvOptions{maxUploadBytes: 10 * 1024 * 1024})
}

func setupTestEnvWithOpts(t *testing.T, opts testEnvOptions) *testEnv {
	t.Helper()
	if opts.maxUploadBytes <= 0 {
		opts.maxUploadBytes = 10 * 1024 * 1024
	}
	database, err := db.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := database.Migrate(); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	cfg := &config.Config{
		Env:              "development",
		StorageDir:       t.TempDir(),
		MaxUploadBytes:   opts.maxUploadBytes,
		JWTSecret:        "test-jwt-secret",
		MasterKey:        "test-master-key",
		DefaultAdminUser: "admin",
		DefaultAdminPass: "secret123",
		PublicBaseURL:    "http://bossdesk.test",
		CORSOrigins:      []string{"*"},
	}

	shouldFail := false
	lastJevReq := ""
	var jevHandler http.HandlerFunc = func(w http.ResponseWriter, r *http.Request) {
		if shouldFail {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		rawBytes, _ := json.Marshal(body)
		lastJevReq = string(rawBytes)
		var picked string
		if msgs, ok := body["messages"].([]any); ok && len(msgs) > 1 {
			if userMsg, ok := msgs[1].(map[string]any); ok {
				content := userMsg["content"].(string)
				if idx := strings.Index(content, "Available Agents:\n"); idx >= 0 {
					var cands []map[string]any
					if json.Unmarshal([]byte(content[idx+len("Available Agents:\n"):]), &cands) == nil {
						for _, c := range cands {
							if c["name"] == "WorkerB" {
								picked = c["id"].(string)
							}
						}
					}
				}
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]string{"content": `{"agent_id":"` + picked + `","reason":"Go task matches WorkerB"}`}},
			},
		})
	}
	jevClient := taskinfra.NewOpenAIJevClientWithHTTP(&http.Client{
		Timeout:   5 * time.Second,
		Transport: handlerRoundTripper{handler: jevHandler},
	})

	authRepo := authinfra.NewSQLRepository(database)
	settingsRepo := settingsinfra.NewSQLRepository(database)
	rbacRepo := rbacinfra.NewSQLRepository(database)
	teamRepo := teaminfra.NewSQLRepository(database)
	agentRepo := agentinfra.NewSQLRepository(database)
	fileRepo := fileinfra.NewSQLRepository(database)
	eventRepo := eventinfra.NewSQLRepository(database)
	taskRepo := taskinfra.NewSQLRepository(database)

	authSvc := authapp.NewService(authRepo, cfg.JWTSecret)
	settingsSvc := settingsapp.NewService(settingsRepo, cfg.MasterKey)
	rbacSvc := rbacapp.NewService(database, rbacRepo)
	teamSvc := teamapp.NewService(database, teamRepo)
	agentSvc := agentapp.NewService(database, agentRepo, rbacRepo, teamRepo, settingsSvc, cfg.MasterKey)
	fileSvc, err := fileapp.NewService(fileRepo, cfg.StorageDir, cfg.MaxUploadBytes)
	if err != nil {
		t.Fatalf("file service: %v", err)
	}
	eventSvc := eventapp.NewServiceWithOptions(eventRepo, agentSvc, opts.webhookClient, 10*time.Millisecond)
	taskSvc := taskapp.NewService(database, taskRepo, agentRepo, rbacRepo, teamRepo, fileRepo, settingsSvc, eventSvc, jevClient)

	ctx := context.Background()
	if err := authSvc.Bootstrap(ctx, cfg.DefaultAdminUser, cfg.DefaultAdminPass); err != nil {
		t.Fatalf("bootstrap admin: %v", err)
	}
	if err := settingsSvc.Bootstrap(ctx, cfg.PublicBaseURL); err != nil {
		t.Fatalf("bootstrap settings: %v", err)
	}
	if err := rbacSvc.Bootstrap(ctx); err != nil {
		t.Fatalf("bootstrap rbac: %v", err)
	}

	router := buildRouter(
		cfg, authSvc, agentSvc,
		authhttp.NewHandler(authSvc),
		settingshttp.NewHandler(settingsSvc),
		rbachttp.NewHandler(rbacSvc),
		teamhttp.NewHandler(teamSvc),
		agenthttp.NewHandler(agentSvc),
		filehttp.NewHandler(fileSvc),
		eventhttp.NewHandler(eventSvc),
		taskhttp.NewHandler(taskSvc),
		mcpadapter.NewServerBundle(agentSvc, taskSvc, eventSvc),
	)
	client := &http.Client{Transport: handlerRoundTripper{handler: router}}

	loginResp := doJSON(t, client, http.MethodPost, cfg.PublicBaseURL+"/api/v1/admin/auth/login", "", map[string]string{
		"username": cfg.DefaultAdminUser,
		"password": cfg.DefaultAdminPass,
	}, http.StatusOK)
	token := loginResp["data"].(map[string]any)["token"].(string)

	return &testEnv{
		baseURL:    cfg.PublicBaseURL,
		client:     client,
		adminToken: token,
		shouldFail: &shouldFail,
		lastJevReq: &lastJevReq,
		eventRepo:  eventRepo,
		cleanup: func() {
			eventSvc.Shutdown()
			_ = database.Close()
		},
	}
}

func TestEndToEndWorkflow(t *testing.T) {
	env := setupTestEnv(t)
	defer env.cleanup()
	client := env.client
	baseURL := env.baseURL

	// 1. Fetch roles & permissions (with zh i18n check)
	reqPerm, _ := http.NewRequest(http.MethodGet, baseURL+"/api/v1/admin/permissions", nil)
	reqPerm.Header.Set("Authorization", "Bearer "+env.adminToken)
	reqPerm.Header.Set("Accept-Language", "zh-CN")
	respPerm, err := client.Do(reqPerm)
	if err != nil {
		t.Fatalf("get permissions: %v", err)
	}
	respPerm.Body.Close()
	if respPerm.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for permissions, got %d", respPerm.StatusCode)
	}

	rolesData := doJSON(t, client, http.MethodGet, baseURL+"/api/v1/admin/roles", env.adminToken, nil, http.StatusOK)["data"].([]any)
	roleIDByCode := map[string]string{}
	for _, r := range rolesData {
		m := r.(map[string]any)
		roleIDByCode[m["code"].(string)] = m["id"].(string)
	}

	// 2. Create two AI Teams: Alpha and Beta
	teamAlpha := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/teams", env.adminToken, map[string]any{
		"name": "Team Alpha",
	}, http.StatusCreated)["data"].(map[string]any)["id"].(string)
	teamBeta := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/teams", env.adminToken, map[string]any{
		"name": "Team Beta",
	}, http.StatusCreated)["data"].(map[string]any)["id"].(string)

	// 3. Create ManagerA (manages Team Alpha), WorkerB (in Team Alpha), WorkerC (in Team Beta)
	mgrCreated := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/agents", env.adminToken, map[string]any{
		"name":             "ManagerA",
		"capability_desc":  "Plans and coordinates projects",
		"role_ids":         []string{roleIDByCode["manager"]},
		"managed_team_ids": []string{teamAlpha},
	}, http.StatusCreated)["data"].(map[string]any)
	mgrID := mgrCreated["agent"].(map[string]any)["id"].(string)
	mgrInitURL := mgrCreated["init_url"].(string)

	workerBCreated := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/agents", env.adminToken, map[string]any{
		"name":            "WorkerB",
		"capability_desc": "Backend Go developer",
		"role_ids":        []string{roleIDByCode["executor"]},
		"member_team_ids": []string{teamAlpha},
	}, http.StatusCreated)["data"].(map[string]any)
	workerBID := workerBCreated["agent"].(map[string]any)["id"].(string)
	workerBKey := fetchHandbookAndExtractKey(t, client, baseURL, workerBCreated["init_url"].(string))

	workerCCreated := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/agents", env.adminToken, map[string]any{
		"name":            "WorkerC",
		"capability_desc": "Isolated specialist in Beta",
		"role_ids":        []string{roleIDByCode["executor"]},
		"member_team_ids": []string{teamBeta},
	}, http.StatusCreated)["data"].(map[string]any)
	workerCID := workerCCreated["agent"].(map[string]any)["id"].(string)
	workerCKey := fetchHandbookAndExtractKey(t, client, baseURL, workerCCreated["init_url"].(string))

	// 4. Verify Handbook -> Activate -> Handbook Expires (410 Gone)
	mgrKey := fetchHandbookAndExtractKey(t, client, baseURL, mgrInitURL)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/activate", mgrKey, nil, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/activate", workerBKey, nil, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/activate", workerCKey, nil, http.StatusOK)

	respGone, err := client.Get(mgrInitURL)
	if err != nil {
		t.Fatalf("get expired init url: %v", err)
	}
	respGone.Body.Close()
	if respGone.StatusCode != http.StatusGone {
		t.Fatalf("expected 410 Gone after activation, got %d", respGone.StatusCode)
	}

	// 5. Configure settings (default_agent_id = mgrID) + Jev enabled
	doJSON(t, client, http.MethodPut, baseURL+"/api/v1/admin/settings", env.adminToken, map[string]any{
		"default_agent_id": mgrID,
		"jev_enabled":      true,
		"jev_base_url":     "http://jev.local",
		"jev_api_key":      "jev-secret",
		"jev_model":        "jev-1",
		"public_base_url":  baseURL,
	}, http.StatusOK)

	// Jev auto-dispatch selects WorkerB
	jevTask := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/tasks", env.adminToken, map[string]any{
		"title":       "Write Go API",
		"description": "Implement REST handler",
		"priority":    "high",
	}, http.StatusCreated)["data"].(map[string]any)
	if jevTask["assignee_id"] != workerBID || jevTask["dispatch_mode"] != "jev" {
		t.Fatalf("expected jev dispatch to WorkerB, got assignee=%v mode=%v", jevTask["assignee_id"], jevTask["dispatch_mode"])
	}

	// Jev failure falls back to default_agent_id (ManagerA)
	*env.shouldFail = true
	parentTask := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/tasks", env.adminToken, map[string]any{
		"title":       "Build Complex Feature",
		"description": "Needs planning and splitting",
	}, http.StatusCreated)["data"].(map[string]any)
	if parentTask["assignee_id"] != mgrID || parentTask["dispatch_mode"] != "default_fallback" {
		t.Fatalf("expected fallback dispatch to ManagerA, got assignee=%v mode=%v", parentTask["assignee_id"], parentTask["dispatch_mode"])
	}
	parentID := parentTask["id"].(string)

	// 6. ManagerA claims parent task, attempts forbidden split to Team Beta (403), then splits Sub1 -> Sub2 to Team Alpha (WorkerB)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+parentID+"/claim", mgrKey, nil, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+parentID+"/split", mgrKey, map[string]any{
		"subtasks": []map[string]any{
			{"title": "Illegal Beta Task", "description": "cross team", "assignee_id": workerCID},
		},
	}, http.StatusForbidden)

	subs := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+parentID+"/split", mgrKey, map[string]any{
		"subtasks": []map[string]any{
			{"title": "Subtask 1", "description": "Step 1", "assignee_id": workerBID},
			{"title": "Subtask 2", "description": "Step 2", "assignee_id": workerBID, "predecessor_step_indices": []int{0}},
		},
	}, http.StatusCreated)["data"].([]any)
	sub1ID := subs[0].(map[string]any)["id"].(string)
	sub2ID := subs[1].(map[string]any)["id"].(string)
	if subs[0].(map[string]any)["status"] != "ready" || subs[1].(map[string]any)["status"] != "blocked" {
		t.Fatalf("expected Sub1=ready and Sub2=blocked, got %v / %v", subs[0].(map[string]any)["status"], subs[1].(map[string]any)["status"])
	}

	// WorkerB cannot see ManagerA's parent task.
	doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/tasks/"+parentID, workerBKey, nil, http.StatusForbidden)

	// ManagerA cannot complete parent task while subtasks remain unfinished (422).
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+parentID+"/submit", mgrKey, map[string]any{
		"status":            "completed",
		"result_summary_md": "Premature",
	}, http.StatusUnprocessableEntity)

	// 7. WorkerB uploads deliverable file, completes Sub1 -> Sub2 unlocks, WorkerB downloads deliverable, WorkerC gets 403
	fileID := uploadTestFile(t, client, baseURL, workerBKey, "spec.txt", "hello deliverable")
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+sub1ID+"/claim", workerBKey, nil, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+sub1ID+"/submit", workerBKey, map[string]any{
		"status":               "completed",
		"result_summary_md":    "Sub1 done",
		"result_payload":       map[string]int{"step": 1},
		"deliverable_file_ids": []string{fileID},
	}, http.StatusOK)

	// Inspect Sub2 -> status=ready, prerequisite_deliverables has Sub1 + deliverable file
	sub2Detail := doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/tasks/"+sub2ID, workerBKey, nil, http.StatusOK)["data"].(map[string]any)
	if sub2Detail["status"] != "ready" {
		t.Fatalf("expected Sub2 unlocked to ready, got %v", sub2Detail["status"])
	}
	prereqs := sub2Detail["prerequisite_deliverables"].([]any)
	if len(prereqs) != 1 || prereqs[0].(map[string]any)["task_id"] != sub1ID {
		t.Fatalf("unexpected prerequisite_deliverables: %+v", prereqs)
	}
	downloadCheck(t, client, baseURL+"/api/v1/files/"+fileID+"/download", workerBKey, http.StatusOK)
	downloadCheck(t, client, baseURL+"/api/v1/files/"+fileID+"/download", workerCKey, http.StatusForbidden)

	// WorkerB finishes Sub2 -> ManagerA receives task.subtasks_all_finished event with Markdown task links
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+sub2ID+"/claim", workerBKey, nil, http.StatusOK)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+sub2ID+"/submit", workerBKey, map[string]any{
		"status":            "completed",
		"result_summary_md": "Sub2 done",
	}, http.StatusOK)

	mgrEvents := doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/events?unread_only=true", mgrKey, nil, http.StatusOK)["data"].([]any)
	foundAllFinished := false
	for _, ev := range mgrEvents {
		m := ev.(map[string]any)
		if m["event_type"] == "task.subtasks_all_finished" && strings.Contains(m["content_md"].(string), "bossdesk://tasks/") {
			foundAllFinished = true
		}
	}
	if !foundAllFinished {
		t.Fatalf("expected ManagerA inbox to receive task.subtasks_all_finished with markdown task links")
	}

	// ManagerA confirms & completes parent task
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+parentID+"/submit", mgrKey, map[string]any{
		"status":            "completed",
		"result_summary_md": "All subtasks verified and integrated.",
	}, http.StatusOK)

	// 8. Admin sends user feedback on completed parent task -> status becomes reopened + unread event delivered
	fbFileID := uploadTestFile(t, client, baseURL, env.adminToken, "feedback.txt", "please revise")
	reopened := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/tasks/"+parentID+"/feedback", env.adminToken, map[string]any{
		"message":  "Please include benchmark numbers.",
		"file_ids": []string{fbFileID},
	}, http.StatusOK)["data"].(map[string]any)
	if reopened["status"] != "reopened" {
		t.Fatalf("expected task status reopened after user feedback, got %v", reopened["status"])
	}
	mgrParentDetail := doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/tasks/"+parentID, mgrKey, nil, http.StatusOK)["data"].(map[string]any)
	unreadList := mgrParentDetail["unread_events"].([]any)
	if len(unreadList) == 0 {
		t.Fatalf("expected unread feedback event returned with task detail")
	}
	lastEvtID := unreadList[len(unreadList)-1].(map[string]any)["id"].(string)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/events/ack", mgrKey, map[string]any{
		"event_ids": []string{lastEvtID},
	}, http.StatusOK)

	// 9. Partial cascade cancellation: Root (ready) -> ReadyChild (blocked) & StartedSub (in_progress)
	rootID := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/tasks", env.adminToken, map[string]any{
		"title": "Cancel Root", "description": "root", "assignee_id": workerBID,
	}, http.StatusCreated)["data"].(map[string]any)["id"].(string)
	_ = doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/tasks", env.adminToken, map[string]any{
		"title": "Cancel Child Blocked", "description": "child", "assignee_id": workerBID,
		"predecessor_task_ids": []string{rootID},
	}, http.StatusCreated)
	subsCancel := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/tasks/"+rootID+"/split", env.adminToken, map[string]any{
		"subtasks": []map[string]any{
			{"title": "Started Sub", "description": "will claim", "assignee_id": workerBID},
		},
	}, http.StatusCreated)["data"].([]any)
	startedSubID := subsCancel[0].(map[string]any)["id"].(string)
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/tasks/"+startedSubID+"/claim", workerBKey, nil, http.StatusOK)

	cancelRes := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/tasks/"+rootID+"/cancel", env.adminToken, nil, http.StatusOK)["data"].(map[string]any)
	cancelled := cancelRes["cancelled_tasks"].([]any)
	rejected := cancelRes["rejected_tasks"].([]any)
	if len(cancelled) != 2 || len(rejected) != 1 || rejected[0].(map[string]any)["task_id"] != startedSubID {
		t.Fatalf("unexpected partial cascade cancel result: cancelled=%d rejected=%+v", len(cancelled), rejected)
	}

	// 10. MCP Streamable HTTP endpoint smoke test using official MCP Go SDK client
	mcpTransport := &mcp.StreamableClientTransport{
		Endpoint:   baseURL + "/mcp",
		HTTPClient: &http.Client{Transport: bearerRoundTripper{token: workerBKey, base: client.Transport}},
	}
	mcpClient := mcp.NewClient(&mcp.Implementation{Name: "test-agent", Version: "1.0.0"}, nil)
	session, err := mcpClient.Connect(context.Background(), mcpTransport, nil)
	if err != nil {
		t.Fatalf("connect mcp streamable: %v", err)
	}
	defer session.Close()

	toolsRes, err := session.ListTools(context.Background(), nil)
	if err != nil || len(toolsRes.Tools) == 0 {
		t.Fatalf("list mcp tools failed: %v", err)
	}
	callRes, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "get_my_profile",
		Arguments: map[string]any{},
	})
	if err != nil || callRes.IsError {
		t.Fatalf("call get_my_profile mcp tool failed: %v", err)
	}
}

func TestDiamondDeduplicationCycleAndRotation(t *testing.T) {
	env := setupTestEnv(t)
	defer env.cleanup()
	client := env.client
	baseURL := env.baseURL

	rolesData := doJSON(t, client, http.MethodGet, baseURL+"/api/v1/admin/roles", env.adminToken, nil, http.StatusOK)["data"].([]any)
	var execRoleID string
	for _, r := range rolesData {
		m := r.(map[string]any)
		if m["code"] == "executor" {
			execRoleID = m["id"].(string)
		}
	}

	ag := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/agents", env.adminToken, map[string]any{
		"name":            "SoloWorker",
		"capability_desc": "Executes DAG tasks",
		"role_ids":        []string{execRoleID},
	}, http.StatusCreated)["data"].(map[string]any)
	agID := ag["agent"].(map[string]any)["id"].(string)
	oldKey := fetchHandbookAndExtractKey(t, client, baseURL, ag["init_url"].(string))
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/activate", oldKey, nil, http.StatusOK)

	// Rotate credentials -> old key rejected (401), new init URL works until activated.
	rot := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/agents/"+agID+"/rotate-credentials", env.adminToken, nil, http.StatusOK)["data"].(map[string]any)
	doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/profile", oldKey, nil, http.StatusUnauthorized)
	newKey := fetchHandbookAndExtractKey(t, client, baseURL, rot["init_url"].(string))
	doJSON(t, client, http.MethodPost, baseURL+"/api/v1/agent/activate", newKey, nil, http.StatusOK)

	// Diamond DAG: A -> B, A -> C, (B, C) -> D
	taskA := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/tasks", env.adminToken, map[string]any{
		"title": "Task A", "description": "root", "assignee_id": agID,
	}, http.StatusCreated)["data"].(map[string]any)["id"].(string)
	taskB := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/tasks", env.adminToken, map[string]any{
		"title": "Task B", "description": "left", "assignee_id": agID, "predecessor_task_ids": []string{taskA},
	}, http.StatusCreated)["data"].(map[string]any)["id"].(string)
	taskC := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/tasks", env.adminToken, map[string]any{
		"title": "Task C", "description": "right", "assignee_id": agID, "predecessor_task_ids": []string{taskA},
	}, http.StatusCreated)["data"].(map[string]any)["id"].(string)
	taskD := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/admin/tasks", env.adminToken, map[string]any{
		"title": "Task D", "description": "join", "assignee_id": agID, "predecessor_task_ids": []string{taskB, taskC},
	}, http.StatusCreated)["data"].(map[string]any)["id"].(string)

	// Cycle check: setting Task A to depend on Task D must fail with 400 DEPENDENCY_CYCLE.
	cycleResp := doJSON(t, client, http.MethodPut, baseURL+"/api/v1/admin/tasks/"+taskA+"/dependencies", env.adminToken, map[string]any{
		"predecessor_task_ids": []string{taskD},
	}, http.StatusBadRequest)
	if cycleResp["error"].(map[string]any)["code"] != "DEPENDENCY_CYCLE" {
		t.Fatalf("expected DEPENDENCY_CYCLE, got %+v", cycleResp)
	}

	// Inspect Task D -> prerequisite_deliverables must contain A, B, C exactly once each (len = 3).
	detailD := doJSON(t, client, http.MethodGet, baseURL+"/api/v1/agent/tasks/"+taskD, newKey, nil, http.StatusOK)["data"].(map[string]any)
	prereqs := detailD["prerequisite_deliverables"].([]any)
	if len(prereqs) != 3 {
		t.Fatalf("expected 3 deduplicated prerequisite deliverables (A, B, C), got %d", len(prereqs))
	}
	seen := map[string]bool{}
	for _, p := range prereqs {
		seen[p.(map[string]any)["task_id"].(string)] = true
	}
	if !seen[taskA] || !seen[taskB] || !seen[taskC] {
		t.Fatalf("missing expected diamond ancestors in %+v", seen)
	}
}

type bearerRoundTripper struct {
	token string
	base  http.RoundTripper
}

func (b bearerRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	clone := r.Clone(r.Context())
	clone.Header.Set("Authorization", "Bearer "+b.token)
	return b.base.RoundTrip(clone)
}

func fetchHandbookAndExtractKey(t *testing.T, client *http.Client, _ string, initURL string) string {
	t.Helper()
	resp, err := client.Get(initURL)
	if err != nil {
		t.Fatalf("get init handbook: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for handbook, got %d", resp.StatusCode)
	}
	raw, _ := io.ReadAll(resp.Body)
	marker := "- **API Key**: `"
	idx := strings.Index(string(raw), marker)
	if idx < 0 {
		t.Fatalf("api key marker not found in handbook:\n%s", string(raw))
	}
	rest := string(raw)[idx+len(marker):]
	end := strings.Index(rest, "`")
	return rest[:end]
}

func uploadTestFile(t *testing.T, client *http.Client, baseURL, token, filename, content string) string {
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
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("upload status %d: %s", resp.StatusCode, string(body))
	}
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return out["data"].(map[string]any)["id"].(string)
}

func downloadCheck(t *testing.T, client *http.Client, url, token string, wantStatus int) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("download file: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != wantStatus {
		t.Fatalf("download status got %d want %d", resp.StatusCode, wantStatus)
	}
}

func doJSON(t *testing.T, client *http.Client, method, url, token string, body any, wantStatus int) map[string]any {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("do request %s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	rawResp, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != wantStatus {
		t.Fatalf("%s %s status got %d want %d: %s", method, url, resp.StatusCode, wantStatus, string(rawResp))
	}
	var out map[string]any
	_ = json.Unmarshal(rawResp, &out)
	return out
}
