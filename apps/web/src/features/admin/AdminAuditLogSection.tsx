import {
	type AdminAuditLog,
	type AdminUserRef,
	extractApiErrorMessage,
} from "@qafia/api-client";
import { useInfiniteQuery } from "@tanstack/react-query";
import { useId, useState } from "react";
import { useApiClient } from "../../app/providers";
import { FormAlert, INPUT_CLASS } from "../auth/AuthPrimitives";
import {
	AUDIT_ACTION_META,
	AUDIT_ACTION_OPTIONS,
	AUDIT_TARGET_TYPE_OPTIONS,
	type AdminAuditLogAction,
	type AdminAuditLogFilters,
	type AdminAuditLogsPageData,
	type AdminAuditTargetType,
	adminAuditLogsQueryKey,
	fetchAdminAuditLogs,
	formatAdminTimestamp,
} from "./adminApi";

export interface AdminAuditLogSectionProps {
	userId: string;
}

export function AdminAuditLogSection({ userId }: AdminAuditLogSectionProps) {
	const apiClient = useApiClient();
	const actionSelectId = useId();
	const targetTypeSelectId = useId();

	const [filters, setFilters] = useState<AdminAuditLogFilters>({
		action: "",
		targetType: "",
	});

	const hasActiveFilters = filters.action !== "" || filters.targetType !== "";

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
	} = useInfiniteQuery<AdminAuditLogsPageData, unknown>({
		queryKey: adminAuditLogsQueryKey(userId, filters),
		initialPageParam: undefined as string | undefined,
		queryFn: ({ pageParam }) =>
			fetchAdminAuditLogs(apiClient, {
				cursor: typeof pageParam === "string" ? pageParam : undefined,
				limit: 20,
				action: filters.action,
				targetType: filters.targetType,
			}),
		getNextPageParam: (lastPage) =>
			lastPage.pagination.hasMore && lastPage.pagination.nextCursor
				? lastPage.pagination.nextCursor
				: undefined,
	});

	const logs: AdminAuditLog[] = [];
	const seenLogIds = new Set<string>();
	for (const page of data?.pages ?? []) {
		for (const entry of page.data) {
			if (!seenLogIds.has(entry.id)) {
				seenLogIds.add(entry.id);
				logs.push(entry);
			}
		}
	}

	function resetFilters() {
		setFilters({ action: "", targetType: "" });
	}

	return (
		<section aria-label="Moderation audit log" className="min-w-0 space-y-4">
			<div className="grid gap-3 rounded-xl border border-hairline bg-surface p-4 sm:grid-cols-2">
				<div>
					<label
						htmlFor={actionSelectId}
						className="block text-xs font-semibold uppercase tracking-wider text-muted"
					>
						Action
					</label>
					<select
						id={actionSelectId}
						value={filters.action}
						onChange={(event) =>
							setFilters((prev) => ({
								...prev,
								action: event.target.value as AdminAuditLogAction | "",
							}))
						}
						className={`${INPUT_CLASS} mt-1.5 min-h-11`}
					>
						<option value="">All actions</option>
						{AUDIT_ACTION_OPTIONS.map((action) => (
							<option key={action} value={action}>
								{AUDIT_ACTION_META[action].label}
							</option>
						))}
					</select>
				</div>

				<div>
					<label
						htmlFor={targetTypeSelectId}
						className="block text-xs font-semibold uppercase tracking-wider text-muted"
					>
						Target type
					</label>
					<select
						id={targetTypeSelectId}
						value={filters.targetType}
						onChange={(event) =>
							setFilters((prev) => ({
								...prev,
								targetType: event.target.value as AdminAuditTargetType | "",
							}))
						}
						className={`${INPUT_CLASS} mt-1.5 min-h-11`}
					>
						<option value="">All target types</option>
						{AUDIT_TARGET_TYPE_OPTIONS.map((option) => (
							<option key={option.value} value={option.value}>
								{option.label}
							</option>
						))}
					</select>
				</div>

				{hasActiveFilters && (
					<div className="sm:col-span-2">
						<button
							type="button"
							onClick={resetFilters}
							className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-3.5 text-xs font-medium text-ink transition-colors hover:border-accent"
						>
							Reset filters
						</button>
					</div>
				)}
			</div>

			{isPending ? (
				<div
					aria-busy="true"
					aria-label="Loading audit logs"
					className="space-y-3"
				>
					{[1, 2, 3].map((slot) => (
						<div
							key={slot}
							data-testid="audit-log-skeleton"
							className="h-24 animate-pulse rounded-xl border border-hairline bg-surface p-4"
						/>
					))}
				</div>
			) : isError ? (
				<FormAlert variant="error">
					<p>{extractApiErrorMessage(error, "Unable to load audit logs.")}</p>
					<button
						type="button"
						onClick={() => void refetch()}
						disabled={isFetching}
						className="mt-3 inline-flex min-h-11 items-center rounded-lg border border-danger/40 bg-subtle px-4 text-xs font-medium text-ink transition-colors hover:border-danger disabled:opacity-60"
					>
						{isFetching ? "Retrying..." : "Retry"}
					</button>
				</FormAlert>
			) : logs.length === 0 ? (
				<div className="space-y-3 rounded-xl border border-hairline bg-surface p-6 text-center">
					<p className="text-sm text-muted">
						{hasActiveFilters
							? "No audit log entries match the selected filters."
							: "No moderation actions have been recorded yet."}
					</p>
					{hasActiveFilters && (
						<button
							type="button"
							onClick={resetFilters}
							className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-4 text-xs font-medium text-ink transition-colors hover:border-accent"
						>
							Reset filters
						</button>
					)}
				</div>
			) : (
				<div className="min-w-0 space-y-4">
					<div className="space-y-3 md:hidden">
						{logs.map((entry) => {
							const adminRef = entry.admin as AdminUserRef | null | undefined;
							const actionMeta = AUDIT_ACTION_META[entry.action];
							return (
								<article
									key={entry.id}
									className="space-y-2 rounded-xl border border-hairline bg-surface p-4"
								>
									<div className="flex flex-wrap items-center justify-between gap-2">
										<span
											className={`inline-flex items-center rounded-full border px-2.5 py-0.5 text-xs font-semibold ${actionMeta.badgeClass}`}
										>
											{actionMeta.label}
										</span>
										<time
											dateTime={entry.createdAt}
											className="text-xs text-muted"
										>
											{formatAdminTimestamp(entry.createdAt)}
										</time>
									</div>
									<p className="text-xs text-muted">
										Admin:{" "}
										<span className="font-medium text-ink">
											{adminRef?.username
												? `@${adminRef.username}`
												: "Deleted admin"}
										</span>
									</p>
									<p className="break-all text-xs text-muted">
										Target:{" "}
										<span className="font-medium uppercase text-ink">
											{entry.targetType}
										</span>{" "}
										<span className="font-mono text-ink">{entry.targetId}</span>
									</p>
									{entry.reportId && (
										<p className="break-all text-xs text-muted">
											Report:{" "}
											<span className="font-mono text-ink">
												{entry.reportId}
											</span>
										</p>
									)}
									<p className="bidi-plaintext text-sm text-ink">
										{entry.reason}
									</p>
								</article>
							);
						})}
					</div>

					<div className="hidden overflow-x-auto rounded-xl border border-hairline bg-surface md:block">
						<table className="w-full border-collapse text-left text-xs">
							<thead>
								<tr className="border-b border-hairline bg-subtle/60 text-muted">
									<th scope="col" className="px-4 py-3 font-semibold">
										Time
									</th>
									<th scope="col" className="px-4 py-3 font-semibold">
										Admin
									</th>
									<th scope="col" className="px-4 py-3 font-semibold">
										Action
									</th>
									<th scope="col" className="px-4 py-3 font-semibold">
										Target
									</th>
									<th scope="col" className="px-4 py-3 font-semibold">
										Reason
									</th>
								</tr>
							</thead>
							<tbody className="divide-y divide-hairline">
								{logs.map((entry) => {
									const adminRef = entry.admin as
										| AdminUserRef
										| null
										| undefined;
									const actionMeta = AUDIT_ACTION_META[entry.action];
									return (
										<tr key={entry.id} className="align-top">
											<td className="whitespace-nowrap px-4 py-3 text-muted">
												<time dateTime={entry.createdAt}>
													{formatAdminTimestamp(entry.createdAt)}
												</time>
											</td>
											<td className="whitespace-nowrap px-4 py-3 font-medium text-ink">
												{adminRef?.username
													? `@${adminRef.username}`
													: "Deleted admin"}
											</td>
											<td className="whitespace-nowrap px-4 py-3">
												<span
													className={`inline-flex items-center rounded-full border px-2.5 py-0.5 font-semibold ${actionMeta.badgeClass}`}
												>
													{actionMeta.label}
												</span>
											</td>
											<td className="px-4 py-3 text-muted">
												<div className="font-medium uppercase text-ink">
													{entry.targetType}
												</div>
												<div className="break-all font-mono text-[11px] text-muted">
													{entry.targetId}
												</div>
												{entry.reportId && (
													<div className="mt-1 break-all font-mono text-[11px] text-muted">
														Report: {entry.reportId}
													</div>
												)}
											</td>
											<td className="bidi-plaintext max-w-xs px-4 py-3 text-sm text-ink">
												{entry.reason}
											</td>
										</tr>
									);
								})}
							</tbody>
						</table>
					</div>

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
		</section>
	);
}
