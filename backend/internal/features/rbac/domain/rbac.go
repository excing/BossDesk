package domain

import "context"

// Canonical permission codes (Single Source of Truth).
const (
	PermTaskReadOwn    = "task:read_own"
	PermTaskClaim      = "task:claim"
	PermTaskUpdateOwn  = "task:update_own"
	PermTaskSubmitOwn  = "task:submit_own"
	PermTaskCreate     = "task:create"
	PermTaskSplit      = "task:split"
	PermTaskManageDeps = "task:manage_deps"
	PermTaskReview     = "task:review"
	PermFileUpload     = "file:upload"
	PermFileDownload   = "file:download"
)

// PermissionDef describes a system permission for both human UI (i18n) and AI handbooks (English).
type PermissionDef struct {
	Code   string `json:"code"`
	NameEn string `json:"name_en"`
	NameZh string `json:"name_zh"`
	DescEn string `json:"desc_en"`
	DescZh string `json:"desc_zh"`
}

// AllPermissions is the authoritative permission catalog.
var AllPermissions = []PermissionDef{
	{Code: PermTaskReadOwn, NameEn: "Read Own Tasks", NameZh: "查看自身任务", DescEn: "Read assigned tasks, unread events, and prerequisite deliverables.", DescZh: "查看指派给自己的任务、未读事件与前置产出结果。"},
	{Code: PermTaskClaim, NameEn: "Claim Tasks", NameZh: "认领任务", DescEn: "Claim ready or reopened tasks to start execution.", DescZh: "认领已解锁或重新打开的任务开始执行。"},
	{Code: PermTaskUpdateOwn, NameEn: "Update Own Progress", NameZh: "更新自身任务进度", DescEn: "Update progress percentage and status notes on claimed tasks.", DescZh: "更新执行中任务的进度百分比与阶段备注。"},
	{Code: PermTaskSubmitOwn, NameEn: "Submit Own Result", NameZh: "提交任务结果", DescEn: "Submit final deliverables or failure details for claimed tasks.", DescZh: "提交任务的最终产出结果或失败原因。"},
	{Code: PermTaskCreate, NameEn: "Create Tasks", NameZh: "创建与派发任务", DescEn: "Create and assign tasks to agents within managed AI Teams.", DescZh: "在可管理的 AI Team 范围内创建并派发任务。"},
	{Code: PermTaskSplit, NameEn: "Split Subtasks", NameZh: "拆解子任务", DescEn: "Split an assigned task into child subtasks for managed AI Team members.", DescZh: "将复杂任务拆分为子任务并派发给受管 AI Team 成员。"},
	{Code: PermTaskManageDeps, NameEn: "Manage Dependencies", NameZh: "配置前置条件", DescEn: "Configure prerequisite task dependencies when creating or splitting tasks.", DescZh: "为创建或拆解的任务配置前置依赖条件。"},
	{Code: PermTaskReview, NameEn: "Review Tasks", NameZh: "审核关联任务", DescEn: "Review prerequisite tasks or descendant tasks (when parent node task assignee) as approved or rejected.", DescZh: "对前置依赖任务或名下节点子树的下游任务标记 Review 通过或不通过。"},
	{Code: PermFileUpload, NameEn: "Upload Files", NameZh: "上传附件", DescEn: "Upload deliverable or context files via the file API.", DescZh: "通过统一文件接口上传上下文或产出附件。"},
	{Code: PermFileDownload, NameEn: "Download Files", NameZh: "下载附件", DescEn: "Download files attached to accessible tasks or events.", DescZh: "下载有权限访问的任务或事件所关联的附件。"},
}

var validPermissionSet = func() map[string]struct{} {
	m := make(map[string]struct{}, len(AllPermissions))
	for _, p := range AllPermissions {
		m[p.Code] = struct{}{}
	}
	return m
}()

// IsValidPermission reports whether code is a registered system permission.
func IsValidPermission(code string) bool {
	_, ok := validPermissionSet[code]
	return ok
}

// Role represents a customizable RBAC role.
type Role struct {
	ID          string   `json:"id"`
	Code        string   `json:"code"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	IsSystem    bool     `json:"is_system"`
	Permissions []string `json:"permissions"`
	CreatedAt   int64    `json:"created_at"`
	UpdatedAt   int64    `json:"updated_at"`
}

// Repository manages RBAC role persistence.
type Repository interface {
	EnsureSystemRoles(ctx context.Context, roles []Role) error
	List(ctx context.Context) ([]Role, error)
	FindByID(ctx context.Context, id string) (*Role, error)
	Create(ctx context.Context, role Role) error
	Update(ctx context.Context, role Role) error
	Delete(ctx context.Context, id string) error
	ListPermissionsByAgentID(ctx context.Context, agentID string) ([]string, error)
}
