import { type AdminReport, extractApiErrorMessage } from "@qafia/api-client";
import {
	useInfiniteQuery,
	useMutation,
	useQueryClient,
} from "@tanstack/react-query";
import { useId, useState } from "react";
import { useSearchParams } from "react-router";
import { useAuth } from "../../app/auth";
import { useApiClient } from "../../app/providers";
import { FormAlert } from "../auth/AuthPrimitives";
import { type AdminActionConfig, AdminActionModal } from "./AdminActionModal";
import { AdminAuditLogSection } from "./AdminAuditLogSection";
import { AdminReportCard } from "./AdminReportCard";
import {
	ADMIN_REPORT_STATUS_TABS,
	AdminApiError,
	type AdminReportStatus,
	type AdminReportsPageData,
	adminQueryRoot,
	adminReportsQueryKey,
	fetchAdminReports,
	resolveAdminReport,
	setAdminCommentVisibility,
	setAdminPoemVisibility,
	setAdminUserStatus,
	toAdminApiError,
} from "./adminApi";

type AdminSectionTab = "reports" | "audit-logs";

function getSuccessMessage(config: AdminActionConfig): string {
	switch (config.kind) {
		case "resolveReport":
			return config.resolution === "resolved"
				? "Report marked as resolved."
				: "Report marked as dismissed.";
		case "setPoemVisibility":
			return config.isHidden
				? "Poem hidden from public discovery and reader views."
				: "Poem visibility restored.";
		case "setCommentVisibility":
			return config.isHidden
				? "Comment hidden from public discussions."
				: "Comment visibility restored.";
		case "setUserStatus":
			return config.status === "suspended"
				? `User @${config.username} suspended and active sessions revoked.`
				: `User @${config.username} restored to active status.`;
	}
}

export function AdminReportsPage() {
	const apiClient = useApiClient();
	const queryClient = useQueryClient();
	const { user } = useAuth();
	const headingId = useId();
	const [searchParams, setSearchParams] = useSearchParams();

	const activeTab: AdminSectionTab =
		searchParams.get("tab") === "audit-logs" ? "audit-logs" : "reports";

	const [reportStatus, setReportStatus] = useState<AdminReportStatus>("open");
	const [pendingAction, setPendingAction] = useState<AdminActionConfig | null>(
		null,
	);
	const [modalError, setModalError] = useState<AdminApiError | null>(null);
	const [actionFeedback, setActionFeedback] = useState<string | null>(null);

	const userId = user?.id ?? "";

	const {
		data,
		error,
		isPending,
		isError,
		isFetching,
		hasNextPage,
		isFetchingNextPage,
		fetchNextPage,
		refetch,
	} = useInfiniteQuery<AdminReportsPageData, unknown>({
		queryKey: adminReportsQueryKey(userId, reportStatus),
		enabled: Boolean(userId) && activeTab === "reports",
		initialPageParam: undefined as string | undefined,
		queryFn: ({ pageParam }) =>
			fetchAdminReports(apiClient, {
				status: reportStatus,
				cursor: typeof pageParam === "string" ? pageParam : undefined,
				limit: 20,
			}),
		getNextPageParam: (lastPage) =>
			lastPage.pagination.hasMore && lastPage.pagination.nextCursor
				? lastPage.pagination.nextCursor
				: undefined,
	});

	const reports: AdminReport[] = [];
	const seenReportIds = new Set<string>();
	for (const page of data?.pages ?? []) {
		for (const item of page.data) {
			if (!seenReportIds.has(item.id)) {
				seenReportIds.add(item.id);
				reports.push(item);
			}
		}
	}

	const moderationMutation = useMutation({
		mutationFn: async ({
			config,
			reason,
		}: {
			config: AdminActionConfig;
			reason: string;
		}) => {
			switch (config.kind) {
				case "resolveReport":
					return resolveAdminReport(apiClient, {
						reportId: config.reportId,
						resolution: config.resolution,
						reason,
					});
				case "setPoemVisibility":
					return setAdminPoemVisibility(apiClient, {
						poemId: config.poemId,
						isHidden: config.isHidden,
						reason,
						reportId: config.reportId,
					});
				case "setCommentVisibility":
					return setAdminCommentVisibility(apiClient, {
						commentId: config.commentId,
						isHidden: config.isHidden,
						reason,
						reportId: config.reportId,
					});
				case "setUserStatus":
					return setAdminUserStatus(apiClient, {
						userId: config.userId,
						status: config.status,
						reason,
						reportId: config.reportId,
					});
			}
		},
		onSuccess: async (_data, variables) => {
			setModalError(null);
			setPendingAction(null);
			setActionFeedback(getSuccessMessage(variables.config));
			if (userId) {
				await queryClient.invalidateQueries({
					queryKey: adminQueryRoot(userId),
				});
			}
		},
		onError: (err) => {
			setModalError(
				err instanceof AdminApiError
					? err
					: toAdminApiError(err, "Unable to complete moderation action."),
			);
		},
	});

	function handleSectionTabChange(nextTab: AdminSectionTab) {
		setSearchParams(
			(prev) => {
				const next = new URLSearchParams(prev);
				next.set("tab", nextTab);
				return next;
			},
			{ replace: true },
		);
	}

	function handleOpenAction(config: AdminActionConfig) {
		setModalError(null);
		setActionFeedback(null);
		setPendingAction(config);
	}

	function handleCloseModal() {
		if (moderationMutation.isPending) {
			return;
		}
		setModalError(null);
		setPendingAction(null);
	}

	const emptyFallbackTab: AdminReportStatus =
		reportStatus === "open" ? "resolved" : "open";
	const emptyFallbackLabel =
		emptyFallbackTab === "resolved" ? "View Resolved" : "View Open";

	return (
		<section aria-labelledby={headingId} className="min-w-0 space-y-6">
			<header className="space-y-2 border-b border-hairline pb-4">
				<p className="text-xs font-semibold uppercase tracking-widest text-accent">
					Moderation Console
				</p>
				<h1
					id={headingId}
					className="font-display text-3xl font-semibold tracking-tight text-ink"
				>
					Admin Moderation
				</h1>
				<p className="text-sm text-muted">
					Review safety reports, moderate content or accounts, and inspect the
					immutable moderation audit log.
				</p>
			</header>

			<div
				role="tablist"
				aria-label="Admin sections"
				className="flex flex-wrap items-center gap-2 border-b border-hairline pb-3"
			>
				<button
					type="button"
					role="tab"
					aria-selected={activeTab === "reports"}
					onClick={() => handleSectionTabChange("reports")}
					className={[
						"inline-flex min-h-11 items-center rounded-lg px-4 text-sm font-medium transition-colors",
						activeTab === "reports"
							? "bg-accent text-surface"
							: "border border-hairline bg-surface text-muted hover:border-accent hover:text-ink",
					].join(" ")}
				>
					Reports
				</button>
				<button
					type="button"
					role="tab"
					aria-selected={activeTab === "audit-logs"}
					onClick={() => handleSectionTabChange("audit-logs")}
					className={[
						"inline-flex min-h-11 items-center rounded-lg px-4 text-sm font-medium transition-colors",
						activeTab === "audit-logs"
							? "bg-accent text-surface"
							: "border border-hairline bg-surface text-muted hover:border-accent hover:text-ink",
					].join(" ")}
				>
					Audit Log
				</button>
			</div>

			{actionFeedback && (
				<FormAlert variant="success">{actionFeedback}</FormAlert>
			)}

			{activeTab === "reports" ? (
				<div className="space-y-4">
					<div
						role="tablist"
						aria-label="Report status filter"
						className="flex flex-wrap items-center gap-2"
					>
						{ADMIN_REPORT_STATUS_TABS.map((tab) => {
							const selected = reportStatus === tab.value;
							return (
								<button
									key={tab.value}
									type="button"
									role="tab"
									aria-selected={selected}
									onClick={() => setReportStatus(tab.value)}
									className={[
										"inline-flex min-h-11 min-w-11 items-center rounded-lg border px-4 text-xs font-semibold transition-colors",
										selected
											? "border-accent bg-subtle text-accent"
											: "border-hairline bg-surface text-muted hover:border-accent hover:text-ink",
									].join(" ")}
								>
									{tab.label}
								</button>
							);
						})}
					</div>

					{isPending ? (
						<div
							aria-busy="true"
							aria-label="Loading moderation reports"
							className="space-y-3"
						>
							{[1, 2, 3].map((slot) => (
								<div
									key={slot}
									data-testid="admin-report-skeleton"
									className="h-44 animate-pulse rounded-xl border border-hairline bg-surface p-5"
								/>
							))}
						</div>
					) : isError ? (
						<FormAlert variant="error">
							<p>
								{extractApiErrorMessage(
									error,
									"Unable to load moderation reports.",
								)}
							</p>
							<button
								type="button"
								onClick={() => void refetch()}
								disabled={isFetching}
								className="mt-3 inline-flex min-h-11 items-center rounded-lg border border-danger/40 bg-subtle px-4 text-xs font-medium text-ink transition-colors hover:border-danger disabled:opacity-60"
							>
								{isFetching ? "Retrying..." : "Retry"}
							</button>
						</FormAlert>
					) : reports.length === 0 ? (
						<div className="space-y-3 rounded-xl border border-hairline bg-surface p-6 text-center">
							<p className="text-sm text-muted">
								No {reportStatus} moderation reports right now.
							</p>
							<div className="flex flex-wrap justify-center gap-2">
								<button
									type="button"
									onClick={() => setReportStatus(emptyFallbackTab)}
									className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-4 text-xs font-medium text-ink transition-colors hover:border-accent"
								>
									{emptyFallbackLabel}
								</button>
								<button
									type="button"
									onClick={() => handleSectionTabChange("audit-logs")}
									className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-surface px-4 text-xs font-medium text-ink transition-colors hover:border-accent"
								>
									Open Audit Log
								</button>
							</div>
						</div>
					) : (
						<div className="space-y-4">
							{reports.map((report) => (
								<AdminReportCard
									key={report.id}
									report={report}
									currentUserId={userId}
									onAction={handleOpenAction}
								/>
							))}

							{hasNextPage && (
								<div className="flex justify-center pt-2">
									<button
										type="button"
										onClick={() => void fetchNextPage()}
										disabled={isFetchingNextPage}
										className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-surface px-5 text-sm font-medium text-ink transition-colors hover:border-accent disabled:opacity-60"
									>
										{isFetchingNextPage ? "Loading more..." : "Load more"}
									</button>
								</div>
							)}
						</div>
					)}
				</div>
			) : (
				<AdminAuditLogSection userId={userId} />
			)}

			{pendingAction && (
				<AdminActionModal
					action={pendingAction}
					isPending={moderationMutation.isPending}
					serverError={modalError}
					onClose={handleCloseModal}
					onConfirm={(reason) =>
						moderationMutation.mutate({ config: pendingAction, reason })
					}
				/>
			)}
		</section>
	);
}
