package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	agentapp "bossdesk/internal/features/agent/application"
	eventapp "bossdesk/internal/features/event/application"
	taskapp "bossdesk/internal/features/task/application"
	taskdomain "bossdesk/internal/features/task/domain"
	apperr "bossdesk/internal/shared/errors"
	"bossdesk/internal/shared/httpkit"
)

// ServerBundle exposes Streamable HTTP and SSE MCP handlers backed by BossDesk application services.
type ServerBundle struct {
	StreamableHTTP http.Handler
	SSE            http.Handler
}

// NewServerBundle builds authenticated MCP Streamable HTTP and SSE handlers.
func NewServerBundle(
	agentSvc *agentapp.Service,
	taskSvc *taskapp.Service,
	eventSvc *eventapp.Service,
) *ServerBundle {
	buildServer := func(r *http.Request) *mcp.Server {
		principal, ok := httpkit.GetPrincipal(r.Context())
		if !ok || principal.IsAdmin {
			return nil
		}
		return newAgentMCPServer(principal, agentSvc, taskSvc, eventSvc)
	}

	streamable := mcp.NewStreamableHTTPHandler(buildServer, &mcp.StreamableHTTPOptions{
		Stateless:    true,
		JSONResponse: true,
	})
	sse := mcp.NewSSEHandler(buildServer, nil)

	return &ServerBundle{
		StreamableHTTP: streamable,
		SSE:            sse,
	}
}

func newAgentMCPServer(
	principal httpkit.Principal,
	agentSvc *agentapp.Service,
	taskSvc *taskapp.Service,
	eventSvc *eventapp.Service,
) *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{
		Name:    "bossdesk-mcp",
		Version: "1.0.0",
	}, nil)

	type emptyArgs struct{}

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "activate_agent",
		Description: "Verify connectivity, activate this agent, expire onboarding link, and return agent profile.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ emptyArgs) (*mcp.CallToolResult, any, error) {
		profile, err := agentSvc.GetProfile(ctx, principal.ActorID)
		if err != nil {
			return nil, nil, err
		}
		return formatToolResult(map[string]any{"activated": true, "agent": profile}, nil)
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "get_my_profile",
		Description: "Get current agent identity, RBAC permissions, and managed AI Team members.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ emptyArgs) (*mcp.CallToolResult, any, error) {
		res, err := agentSvc.GetProfile(ctx, principal.ActorID)
		return formatToolResult(res, err)
	})

	type listTasksArgs struct {
		Scope           string `json:"scope,omitempty" jsonschema:"assigned (default), dispatched, or tree"`
		RootTaskID      string `json:"root_task_id,omitempty" jsonschema:"Optional filter by root task UUID"`
		Status          string `json:"status,omitempty" jsonschema:"Optional filter: blocked, ready, in_progress, reopened, completed, failed, cancelled"`
		HasUnreadEvents *bool  `json:"has_unread_events,omitempty" jsonschema:"Optional filter for tasks with unread inbox events"`
		SortBy          string `json:"sort_by,omitempty" jsonschema:"created_at (default), priority, or due_at"`
		Limit           int    `json:"limit,omitempty" jsonschema:"Max items (default 50)"`
		Offset          int    `json:"offset,omitempty" jsonschema:"Pagination offset"`
	}
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "list_my_tasks",
		Description: "List tasks assigned to (or dispatched by, or in subtree of) this agent, including unread event counts and child subtask completion summary.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args listTasksArgs) (*mcp.CallToolResult, any, error) {
		limit := args.Limit
		if limit <= 0 || limit > 200 {
			limit = 50
		}
		offset := args.Offset
		if offset < 0 {
			offset = 0
		}
		res, err := taskSvc.ListTasks(ctx, principal, taskdomain.ListFilter{
			Scope:           args.Scope,
			RootTaskID:      args.RootTaskID,
			Status:          args.Status,
			HasUnreadEvents: args.HasUnreadEvents,
			SortBy:          args.SortBy,
			Limit:           limit,
			Offset:          offset,
		})
		return formatToolResult(res, err)
	})

	type taskIDArgs struct {
		TaskID string `json:"task_id" jsonschema:"Target task UUID"`
	}
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "get_task_detail",
		Description: "Get task detail, unread inbox events/user feedback, child subtasks, and deduplicated prerequisite deliverables.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args taskIDArgs) (*mcp.CallToolResult, any, error) {
		res, err := taskSvc.GetTaskDetail(ctx, principal, args.TaskID)
		return formatToolResult(res, err)
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "claim_task",
		Description: "Claim a ready or reopened task assigned to you to start execution.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args taskIDArgs) (*mcp.CallToolResult, any, error) {
		res, err := taskSvc.ClaimTask(ctx, principal, args.TaskID)
		return formatToolResult(res, err)
	})

	type progressArgs struct {
		TaskID       string `json:"task_id" jsonschema:"Target task UUID"`
		Progress     int    `json:"progress" jsonschema:"Progress percentage from 0 to 100"`
		ProgressNote string `json:"progress_note,omitempty" jsonschema:"Optional status note"`
	}
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "update_task_progress",
		Description: "Update progress percentage and note for an active task.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args progressArgs) (*mcp.CallToolResult, any, error) {
		res, err := taskSvc.UpdateProgress(ctx, principal, args.TaskID, args.Progress, args.ProgressNote)
		return formatToolResult(res, err)
	})

	type submitArgs struct {
		TaskID             string          `json:"task_id" jsonschema:"Target task UUID"`
		Status             string          `json:"status" jsonschema:"completed or failed"`
		ResultSummaryMD    string          `json:"result_summary_md" jsonschema:"Markdown summary of execution results"`
		ResultStatusNote   string          `json:"result_status_note,omitempty" jsonschema:"Status note or failure reason"`
		ResultPayload      json.RawMessage `json:"result_payload,omitempty" jsonschema:"Optional structured JSON output"`
		DeliverableFileIDs []string        `json:"deliverable_file_ids,omitempty" jsonschema:"Uploaded file IDs attached as deliverables"`
	}
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "submit_task_result",
		Description: "Submit final completion or failure result for a task. Parent tasks cannot be completed until all subtasks reach terminal states.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args submitArgs) (*mcp.CallToolResult, any, error) {
		res, err := taskSvc.SubmitResult(ctx, principal, args.TaskID, taskapp.SubmitCommand{
			Status:             args.Status,
			ResultSummaryMD:    args.ResultSummaryMD,
			ResultStatusNote:   args.ResultStatusNote,
			ResultPayload:      args.ResultPayload,
			DeliverableFileIDs: args.DeliverableFileIDs,
		})
		return formatToolResult(res, err)
	})

	type createTaskArgs struct {
		Title              string   `json:"title" jsonschema:"Task title"`
		Description        string   `json:"description" jsonschema:"Detailed task instructions"`
		Priority           string   `json:"priority,omitempty" jsonschema:"low, medium, high, or urgent"`
		AssigneeID         string   `json:"assignee_id" jsonschema:"Target agent ID within your managed AI Teams"`
		DueAt              *int64   `json:"due_at,omitempty" jsonschema:"Optional UTC ms due timestamp"`
		PredecessorTaskIDs []string `json:"predecessor_task_ids,omitempty" jsonschema:"Optional prerequisite task IDs"`
		ContextFileIDs     []string `json:"context_file_ids,omitempty" jsonschema:"Optional uploaded file IDs"`
	}
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "create_task",
		Description: "Create and assign a task to an agent within your managed AI Teams.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args createTaskArgs) (*mcp.CallToolResult, any, error) {
		aid := args.AssigneeID
		res, err := taskSvc.CreateTask(ctx, principal, taskapp.CreateCommand{
			Title:              args.Title,
			Description:        args.Description,
			Priority:           args.Priority,
			AssigneeID:         &aid,
			DueAt:              args.DueAt,
			PredecessorTaskIDs: args.PredecessorTaskIDs,
			ContextFileIDs:     args.ContextFileIDs,
		})
		return formatToolResult(res, err)
	})

	type splitTaskArgs struct {
		ParentTaskID string                     `json:"parent_task_id" jsonschema:"Parent task UUID assigned to you"`
		Subtasks     []taskapp.SplitSubtaskSpec `json:"subtasks" jsonschema:"List of child subtasks to create and assign"`
	}
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "split_task",
		Description: "Split an assigned task into child subtasks with prerequisites and dispatch them within managed AI Teams.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args splitTaskArgs) (*mcp.CallToolResult, any, error) {
		res, err := taskSvc.SplitTask(ctx, principal, args.ParentTaskID, taskapp.SplitCommand{Subtasks: args.Subtasks})
		return formatToolResult(res, err)
	})

	type createOrSplitArgs struct {
		ParentTaskID       string                     `json:"parent_task_id,omitempty" jsonschema:"Optional parent task UUID when splitting into subtasks"`
		Subtasks           []taskapp.SplitSubtaskSpec `json:"subtasks,omitempty" jsonschema:"Subtasks when parent_task_id is provided"`
		Title              string                     `json:"title,omitempty" jsonschema:"Standalone task title when parent_task_id is omitted"`
		Description        string                     `json:"description,omitempty" jsonschema:"Standalone task description"`
		Priority           string                     `json:"priority,omitempty" jsonschema:"low, medium, high, or urgent"`
		AssigneeID         string                     `json:"assignee_id,omitempty" jsonschema:"Target agent ID within managed AI Teams"`
		DueAt              *int64                     `json:"due_at,omitempty" jsonschema:"Optional UTC ms due timestamp"`
		PredecessorTaskIDs []string                   `json:"predecessor_task_ids,omitempty" jsonschema:"Optional prerequisite task IDs"`
		ContextFileIDs     []string                   `json:"context_file_ids,omitempty" jsonschema:"Optional uploaded file IDs"`
	}
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "create_or_split_subtasks",
		Description: "Create a standalone task (without parent_task_id) or split an assigned parent task into subtasks with prerequisites inside managed AI Teams.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args createOrSplitArgs) (*mcp.CallToolResult, any, error) {
		if strings.TrimSpace(args.ParentTaskID) != "" {
			res, err := taskSvc.SplitTask(ctx, principal, args.ParentTaskID, taskapp.SplitCommand{Subtasks: args.Subtasks})
			return formatToolResult(res, err)
		}
		if strings.TrimSpace(args.Title) == "" || strings.TrimSpace(args.AssigneeID) == "" {
			return nil, nil, apperr.InvalidInput("provide either parent_task_id+subtasks or title+assignee_id")
		}
		aid := args.AssigneeID
		res, err := taskSvc.CreateTask(ctx, principal, taskapp.CreateCommand{
			Title:              args.Title,
			Description:        args.Description,
			Priority:           args.Priority,
			AssigneeID:         &aid,
			DueAt:              args.DueAt,
			PredecessorTaskIDs: args.PredecessorTaskIDs,
			ContextFileIDs:     args.ContextFileIDs,
		})
		return formatToolResult(res, err)
	})

	type listInboxArgs struct {
		UnreadOnly bool   `json:"unread_only,omitempty" jsonschema:"Return only unread events"`
		TaskID     string `json:"task_id,omitempty" jsonschema:"Optional filter by task ID"`
		Limit      int    `json:"limit,omitempty" jsonschema:"Max events (default 50)"`
		Offset     int    `json:"offset,omitempty" jsonschema:"Pagination offset"`
	}
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "list_inbox_events",
		Description: "List inbox events (user feedback, task dispatches, unlocks, downstream updates) addressed to this agent.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args listInboxArgs) (*mcp.CallToolResult, any, error) {
		limit := args.Limit
		if limit <= 0 || limit > 200 {
			limit = 50
		}
		offset := args.Offset
		if offset < 0 {
			offset = 0
		}
		res, err := eventSvc.ListInbox(ctx, principal.EffectiveActorID(), args.UnreadOnly, args.TaskID, limit, offset)
		return formatToolResult(res, err)
	})

	type ackEventsArgs struct {
		EventIDs []string `json:"event_ids" jsonschema:"Event UUIDs to mark as read"`
	}
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "ack_inbox_events",
		Description: "Mark one or more inbox events as read.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args ackEventsArgs) (*mcp.CallToolResult, any, error) {
		count, err := eventSvc.MarkRead(ctx, principal.ActorID, args.EventIDs)
		return formatToolResult(map[string]int64{"marked_read": count}, err)
	})

	type reviewTaskArgs struct {
		TaskID           string `json:"task_id" jsonschema:"Target completed task UUID to review"`
		Decision         string `json:"decision" jsonschema:"approved or rejected"`
		Reason           string `json:"reason,omitempty" jsonschema:"Required explanation when decision is rejected"`
		DownstreamTaskID string `json:"downstream_task_id,omitempty" jsonschema:"Optional active downstream task UUID owned by you that depends on task_id"`
	}
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "review_task",
		Description: "Approve or reject a completed prerequisite task (or any descendant task in your node task subtree). Rejecting reopens both the reviewed task and affected downstream tasks.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args reviewTaskArgs) (*mcp.CallToolResult, any, error) {
		res, err := taskSvc.ReviewTask(ctx, principal, args.TaskID, taskapp.ReviewCommand{
			Decision:         args.Decision,
			Reason:           args.Reason,
			DownstreamTaskID: args.DownstreamTaskID,
		})
		return formatToolResult(res, err)
	})

	registerResources(srv, principal, agentSvc, taskSvc, eventSvc)

	return srv
}

func registerResources(
	srv *mcp.Server,
	principal httpkit.Principal,
	agentSvc *agentapp.Service,
	taskSvc *taskapp.Service,
	eventSvc *eventapp.Service,
) {
	srv.AddResource(&mcp.Resource{
		URI:         "bossdesk://profile",
		Name:        "Agent Profile",
		Description: "Current agent identity, RBAC permissions, and managed AI Team members.",
		MIMEType:    "application/json",
	}, func(ctx context.Context, _ *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		res, err := agentSvc.GetProfile(ctx, principal.ActorID)
		return formatResourceResult("bossdesk://profile", res, err)
	})

	srv.AddResource(&mcp.Resource{
		URI:         "bossdesk://inbox/unread",
		Name:        "Unread Inbox Events",
		Description: "Unread inbox events addressed to this agent.",
		MIMEType:    "application/json",
	}, func(ctx context.Context, _ *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		res, err := eventSvc.ListInbox(ctx, principal.ActorID, true, "", 50, 0)
		return formatResourceResult("bossdesk://inbox/unread", res, err)
	})

	srv.AddResource(&mcp.Resource{
		URI:         "bossdesk://tasks/ready",
		Name:        "Ready Tasks",
		Description: "Unlocked ready tasks assigned to this agent.",
		MIMEType:    "application/json",
	}, func(ctx context.Context, _ *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		res, err := taskSvc.ListTasks(ctx, principal, taskdomain.ListFilter{
			Status: taskdomain.StatusReady,
			SortBy: "priority",
			Limit:  50,
		})
		return formatResourceResult("bossdesk://tasks/ready", res, err)
	})
}

func formatResourceResult(uri string, data any, err error) (*mcp.ReadResourceResult, error) {
	if err != nil {
		return nil, err
	}
	raw, marshalErr := json.MarshalIndent(data, "", "  ")
	if marshalErr != nil {
		return nil, marshalErr
	}
	return &mcp.ReadResourceResult{
		Contents: []*mcp.ResourceContents{
			{
				URI:      uri,
				MIMEType: "application/json",
				Text:     string(raw),
			},
		},
	}, nil
}

func formatToolResult(data any, err error) (*mcp.CallToolResult, any, error) {
	if err != nil {
		return nil, nil, err
	}
	raw, marshalErr := json.MarshalIndent(data, "", "  ")
	if marshalErr != nil {
		return nil, nil, marshalErr
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: string(raw)},
		},
	}, nil, nil
}
