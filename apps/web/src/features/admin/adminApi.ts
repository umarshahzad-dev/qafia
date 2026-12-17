import {
	type AdminAuditLog,
	type AdminCommentVisibility,
	type AdminPoemVisibility,
	type AdminReport,
	type AdminUserStatus,
	type ApiClient,
	type Pagination,
	extractApiErrorDetail,
} from "@qafia/api-client";

export type AdminReportStatus = AdminReport["status"];
export type AdminAuditLogAction = AdminAuditLog["action"];
export type AdminAuditTargetType = AdminAuditLog["targetType"];

export interface AdminAuditLogFilters {
	action: AdminAuditLogAction | "";
	targetType: AdminAuditTargetType | "";
}

export const ADMIN_MAX_REASON_LENGTH = 500;

export const ADMIN_REPORT_STATUS_TABS: readonly {
	value: AdminReportStatus;
	label: string;
}[] = [
	{ value: "open", label: "Open" },
	{ value: "resolved", label: "Resolved" },
	{ value: "dismissed", label: "Dismissed" },
];

export const REPORT_STATUS_META: Record<
	AdminReportStatus,
	{ label: string; badgeClass: string }
> = {
	open: {
		label: "Open",
		badgeClass: "border-warning/40 bg-subtle text-warning",
	},
	resolved: {
		label: "Resolved",
		badgeClass: "border-success/40 bg-subtle text-success",
	},
	dismissed: {
		label: "Dismissed",
		badgeClass: "border-hairline bg-subtle text-muted",
	},
};

export const REPORT_REASON_LABELS: Record<string, string> = {
	spam: "Spam or misleading",
	harassment: "Harassment or abuse",
	hate_speech: "Hate speech",
	copyright: "Copyright infringement",
	impersonation: "Impersonation",
	other: "Other",
};

export function formatReportReason(reason: string): string {
	return REPORT_REASON_LABELS[reason] ?? reason;
}

export const AUDIT_ACTION_OPTIONS: readonly AdminAuditLogAction[] = [
	"hide_poem",
	"unhide_poem",
	"hide_comment",
	"unhide_comment",
	"suspend_user",
	"unsuspend_user",
	"resolve_report",
	"dismiss_report",
];

export const AUDIT_ACTION_META: Record<
	AdminAuditLogAction,
	{ label: string; badgeClass: string }
> = {
	hide_poem: {
		label: "Hide Poem",
		badgeClass: "border-warning/40 bg-subtle text-warning",
	},
	unhide_poem: {
		label: "Unhide Poem",
		badgeClass: "border-success/40 bg-subtle text-success",
	},
	hide_comment: {
		label: "Hide Comment",
		badgeClass: "border-warning/40 bg-subtle text-warning",
	},
	unhide_comment: {
		label: "Unhide Comment",
		badgeClass: "border-success/40 bg-subtle text-success",
	},
	suspend_user: {
		label: "Suspend User",
		badgeClass: "border-danger/40 bg-subtle text-danger",
	},
	unsuspend_user: {
		label: "Unsuspend User",
		badgeClass: "border-success/40 bg-subtle text-success",
	},
	resolve_report: {
		label: "Resolve Report",
		badgeClass: "border-success/40 bg-subtle text-success",
	},
	dismiss_report: {
		label: "Dismiss Report",
		badgeClass: "border-hairline bg-subtle text-muted",
	},
};

export const AUDIT_TARGET_TYPE_OPTIONS: readonly {
	value: AdminAuditTargetType;
	label: string;
}[] = [
	{ value: "poem", label: "Poem" },
	{ value: "comment", label: "Comment" },
	{ value: "user", label: "User" },
	{ value: "report", label: "Report" },
];

export function adminQueryRoot(userId: string) {
	return ["admin", userId] as const;
}

export function adminReportsQueryKey(
	userId: string,
	status: AdminReportStatus,
) {
	return ["admin", userId, "reports", status] as const;
}

export function adminAuditLogsQueryKey(
	userId: string,
	filters: AdminAuditLogFilters,
) {
	return [
		"admin",
		userId,
		"audit-logs",
		filters.action,
		filters.targetType,
	] as const;
}

export class AdminApiError extends Error {
	readonly code?: string;
	readonly fields?: Record<string, string[]>;

	constructor(
		message: string,
		options?: { code?: string; fields?: Record<string, string[]> },
	) {
		super(message);
		this.name = "AdminApiError";
		this.code = options?.code;
		this.fields = options?.fields;
	}
}

export function readApiResultError(result: object): unknown {
	return "error" in result ? (result as { error?: unknown }).error : undefined;
}

export function toAdminApiError(err: unknown, fallback: string): AdminApiError {
	if (err instanceof AdminApiError) {
		return err;
	}
	const detail = extractApiErrorDetail(err, fallback);
	return new AdminApiError(detail.message, {
		code: detail.code,
		fields: detail.fields,
	});
}

function throwIfApiResultFailed(
	result: object & { response?: Response },
	fallback: string,
): void {
	const apiError = readApiResultError(result);
	if (apiError !== undefined) {
		throw toAdminApiError(apiError, fallback);
	}
	if (result.response && !result.response.ok) {
		throw new AdminApiError(`${fallback} (HTTP ${result.response.status}).`);
	}
}

export interface AdminReportsPageData {
	data: AdminReport[];
	pagination: Pagination;
}

export async function fetchAdminReports(
	apiClient: ApiClient,
	params: {
		status: AdminReportStatus;
		cursor?: string;
		limit?: number;
	},
): Promise<AdminReportsPageData> {
	try {
		const result = await apiClient.GET("/api/v1/admin/reports", {
			params: {
				query: {
					status: params.status,
					limit: params.limit ?? 20,
					...(params.cursor ? { cursor: params.cursor } : {}),
				},
			},
		});
		throwIfApiResultFailed(result, "Unable to load moderation reports.");
		return {
			data: Array.isArray(result.data?.data) ? result.data.data : [],
			pagination: result.data?.pagination ?? { hasMore: false },
		};
	} catch (err) {
		throw toAdminApiError(err, "Unable to load moderation reports.");
	}
}

export async function resolveAdminReport(
	apiClient: ApiClient,
	params: {
		reportId: string;
		resolution: "resolved" | "dismissed";
		reason: string;
	},
): Promise<AdminReport> {
	try {
		const result = await apiClient.POST(
			"/api/v1/admin/reports/{reportId}/resolve",
			{
				params: { path: { reportId: params.reportId } },
				body: {
					resolution: params.resolution,
					reason: params.reason,
				},
			},
		);
		throwIfApiResultFailed(result, "Unable to update report status.");
		if (!result.data?.data) {
			throw new AdminApiError("Unable to update report status.");
		}
		return result.data.data;
	} catch (err) {
		throw toAdminApiError(err, "Unable to update report status.");
	}
}

export async function setAdminPoemVisibility(
	apiClient: ApiClient,
	params: {
		poemId: string;
		isHidden: boolean;
		reason: string;
		reportId?: string;
	},
): Promise<AdminPoemVisibility> {
	try {
		const result = await apiClient.POST(
			"/api/v1/admin/poems/{poemId}/visibility",
			{
				params: { path: { poemId: params.poemId } },
				body: {
					isHidden: params.isHidden,
					reason: params.reason,
					...(params.reportId ? { reportId: params.reportId } : {}),
				},
			},
		);
		throwIfApiResultFailed(result, "Unable to update poem visibility.");
		if (!result.data?.data) {
			throw new AdminApiError("Unable to update poem visibility.");
		}
		return result.data.data;
	} catch (err) {
		throw toAdminApiError(err, "Unable to update poem visibility.");
	}
}

export async function setAdminCommentVisibility(
	apiClient: ApiClient,
	params: {
		commentId: string;
		isHidden: boolean;
		reason: string;
		reportId?: string;
	},
): Promise<AdminCommentVisibility> {
	try {
		const result = await apiClient.POST(
			"/api/v1/admin/comments/{commentId}/visibility",
			{
				params: { path: { commentId: params.commentId } },
				body: {
					isHidden: params.isHidden,
					reason: params.reason,
					...(params.reportId ? { reportId: params.reportId } : {}),
				},
			},
		);
		throwIfApiResultFailed(result, "Unable to update comment visibility.");
		if (!result.data?.data) {
			throw new AdminApiError("Unable to update comment visibility.");
		}
		return result.data.data;
	} catch (err) {
		throw toAdminApiError(err, "Unable to update comment visibility.");
	}
}

export async function setAdminUserStatus(
	apiClient: ApiClient,
	params: {
		userId: string;
		status: "active" | "suspended";
		reason: string;
		reportId?: string;
	},
): Promise<AdminUserStatus> {
	try {
		const result = await apiClient.POST("/api/v1/admin/users/{userId}/status", {
			params: { path: { userId: params.userId } },
			body: {
				status: params.status,
				reason: params.reason,
				...(params.reportId ? { reportId: params.reportId } : {}),
			},
		});
		throwIfApiResultFailed(result, "Unable to update account status.");
		if (!result.data?.data) {
			throw new AdminApiError("Unable to update account status.");
		}
		return result.data.data;
	} catch (err) {
		throw toAdminApiError(err, "Unable to update account status.");
	}
}

export interface AdminAuditLogsPageData {
	data: AdminAuditLog[];
	pagination: Pagination;
}

export async function fetchAdminAuditLogs(
	apiClient: ApiClient,
	params: {
		cursor?: string;
		limit?: number;
		action?: AdminAuditLogAction | "";
		targetType?: AdminAuditTargetType | "";
	},
): Promise<AdminAuditLogsPageData> {
	try {
		const result = await apiClient.GET("/api/v1/admin/audit-logs", {
			params: {
				query: {
					limit: params.limit ?? 20,
					...(params.cursor ? { cursor: params.cursor } : {}),
					...(params.action ? { action: params.action } : {}),
					...(params.targetType ? { targetType: params.targetType } : {}),
				},
			},
		});
		throwIfApiResultFailed(result, "Unable to load audit logs.");
		return {
			data: Array.isArray(result.data?.data) ? result.data.data : [],
			pagination: result.data?.pagination ?? { hasMore: false },
		};
	} catch (err) {
		throw toAdminApiError(err, "Unable to load audit logs.");
	}
}

export function countReasonChars(value: string): number {
	return Array.from(value.trim()).length;
}

export function formatAdminTimestamp(iso: string | null | undefined): string {
	if (!iso) {
		return "";
	}
	const parsed = new Date(iso);
	if (Number.isNaN(parsed.getTime())) {
		return "";
	}
	return new Intl.DateTimeFormat("en-US", {
		month: "short",
		day: "numeric",
		year: "numeric",
		hour: "numeric",
		minute: "2-digit",
	}).format(parsed);
}
