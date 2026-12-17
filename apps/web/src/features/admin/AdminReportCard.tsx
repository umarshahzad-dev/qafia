import type { AdminReport, AdminUserRef } from "@qafia/api-client";
import { Link } from "react-router";
import {
	DEFAULT_LANGUAGE_NAMES,
	poemDirection,
	poemFontClass,
	poemTitleFontClass,
} from "../../shared/poetry";
import type { AdminActionConfig } from "./AdminActionModal";
import {
	REPORT_STATUS_META,
	formatAdminTimestamp,
	formatReportReason,
} from "./adminApi";

export interface AdminReportCardProps {
	report: AdminReport;
	currentUserId: string;
	onAction: (config: AdminActionConfig) => void;
}

interface ActionableUser {
	id: string;
	username: string;
	role: string;
	status: string;
}

function StatusIcon({ status }: { status: AdminReport["status"] }) {
	if (status === "resolved") {
		return (
			<svg
				aria-hidden="true"
				viewBox="0 0 16 16"
				fill="currentColor"
				className="h-3.5 w-3.5 shrink-0"
			>
				<path
					fillRule="evenodd"
					d="M8 15A7 7 0 108 1a7 7 0 000 14zm3.28-8.72a.75.75 0 00-1.06-1.06L7 8.44 5.78 7.22a.75.75 0 00-1.06 1.06l1.75 1.75a.75.75 0 001.06 0l3.75-3.75z"
					clipRule="evenodd"
				/>
			</svg>
		);
	}
	if (status === "dismissed") {
		return (
			<svg
				aria-hidden="true"
				viewBox="0 0 16 16"
				fill="currentColor"
				className="h-3.5 w-3.5 shrink-0"
			>
				<path
					fillRule="evenodd"
					d="M8 15A7 7 0 108 1a7 7 0 000 14zM5.25 7.25a.75.75 0 000 1.5h5.5a.75.75 0 000-1.5h-5.5z"
					clipRule="evenodd"
				/>
			</svg>
		);
	}
	return (
		<svg
			aria-hidden="true"
			viewBox="0 0 16 16"
			fill="currentColor"
			className="h-3.5 w-3.5 shrink-0"
		>
			<path
				fillRule="evenodd"
				d="M8 1.5a6.5 6.5 0 100 13 6.5 6.5 0 000-13zM8 4a.75.75 0 01.75.75v3.5a.75.75 0 01-1.5 0v-3.5A.75.75 0 018 4zm0 7a.875.875 0 100-1.75.875.875 0 000 1.75z"
				clipRule="evenodd"
			/>
		</svg>
	);
}

function getActionableUser(report: AdminReport): ActionableUser | null {
	if (!report.target?.exists) {
		return null;
	}
	if (report.targetType === "user" && report.target.user) {
		return report.target.user;
	}
	if (report.targetType === "poem" && report.target.poem) {
		const author = report.target.poem.author as AdminUserRef | null | undefined;
		return author?.id ? author : null;
	}
	if (report.targetType === "comment" && report.target.comment) {
		if (report.target.comment.isDeletedAuthor) {
			return null;
		}
		const author = report.target.comment.author as
			| AdminUserRef
			| null
			| undefined;
		return author?.id ? author : null;
	}
	return null;
}

function getReportTargetSummary(report: AdminReport): string {
	if (!report.target?.exists) {
		return `${report.targetType} (${report.targetId})`;
	}
	if (report.targetType === "poem" && report.target.poem) {
		return `poem "${report.target.poem.title || "Untitled"}"`;
	}
	if (report.targetType === "user" && report.target.user) {
		return `@${report.target.user.username}`;
	}
	return "comment";
}

export function AdminReportCard({
	report,
	currentUserId,
	onAction,
}: AdminReportCardProps) {
	const statusMeta = REPORT_STATUS_META[report.status];
	const reporter = report.reporter as AdminUserRef | null | undefined;
	const resolvedBy = report.resolvedBy as AdminUserRef | null | undefined;

	const poem = report.target?.exists ? report.target.poem : undefined;
	const comment = report.target?.exists ? report.target.comment : undefined;
	const targetUser = report.target?.exists ? report.target.user : undefined;

	const poemAuthor = poem
		? (poem.author as AdminUserRef | null | undefined)
		: null;
	const commentAuthor = comment
		? (comment.author as AdminUserRef | null | undefined)
		: null;

	const actionableUser = getActionableUser(report);
	const canModerateUser =
		actionableUser !== null &&
		actionableUser.id !== currentUserId &&
		actionableUser.role !== "admin";
	const isUserSuspended = actionableUser?.status === "suspended";

	const targetSummary = getReportTargetSummary(report);

	return (
		<article
			aria-label={`Report ${report.id}`}
			className="space-y-4 rounded-xl border border-hairline bg-surface p-5"
		>
			<header className="flex flex-wrap items-start justify-between gap-3 border-b border-hairline pb-3">
				<div className="flex flex-wrap items-center gap-2">
					<span
						className={`inline-flex items-center gap-1 rounded-full border px-2.5 py-0.5 text-xs font-semibold ${statusMeta.badgeClass}`}
					>
						<StatusIcon status={report.status} />
						<span>{statusMeta.label}</span>
					</span>
					<span className="inline-flex items-center rounded-full border border-hairline bg-subtle px-2.5 py-0.5 text-xs font-medium text-ink">
						{formatReportReason(report.reason)}
					</span>
					<span className="inline-flex items-center rounded-full border border-hairline bg-canvas px-2.5 py-0.5 text-xs font-medium uppercase tracking-wide text-muted">
						{report.targetType}
					</span>
				</div>
				<time dateTime={report.createdAt} className="text-xs text-muted">
					{formatAdminTimestamp(report.createdAt)}
				</time>
			</header>

			<div className="space-y-2 text-xs text-muted">
				<p>
					Reported by{" "}
					{reporter?.username ? (
						<Link
							to={`/u/${reporter.username}`}
							className="font-medium text-ink underline decoration-hairline underline-offset-4 hover:text-accent"
						>
							@{reporter.username}
						</Link>
					) : (
						<span className="font-medium text-ink">Deleted user</span>
					)}
				</p>
				{report.details.trim().length > 0 && (
					<p className="bidi-plaintext whitespace-pre-wrap rounded-lg border border-hairline bg-canvas px-3 py-2 text-sm text-ink">
						{report.details}
					</p>
				)}
			</div>

			<div className="rounded-xl border border-hairline bg-subtle/60 p-4">
				{!report.target?.exists ? (
					<p className="text-sm font-medium text-muted">
						Target deleted — this {report.targetType} is no longer available.
					</p>
				) : poem ? (
					<div className="space-y-3">
						<div className="flex flex-wrap items-center justify-between gap-2">
							<div className="flex flex-wrap items-center gap-2 text-xs">
								<span className="rounded-full border border-hairline bg-surface px-2.5 py-0.5 font-medium text-muted">
									{DEFAULT_LANGUAGE_NAMES[poem.language] ?? poem.language}
								</span>
								<span className="rounded-full border border-hairline bg-surface px-2.5 py-0.5 font-medium capitalize text-muted">
									{poem.status}
								</span>
								<span
									className={[
										"rounded-full border px-2.5 py-0.5 font-semibold",
										poem.isHidden
											? "border-warning/40 bg-surface text-warning"
											: "border-success/40 bg-surface text-success",
									].join(" ")}
								>
									{poem.isHidden ? "Hidden" : "Visible"}
								</span>
							</div>
							<Link
								to={`/p/${poem.id}`}
								className="inline-flex min-h-11 items-center text-xs font-medium text-accent underline decoration-hairline underline-offset-4 hover:opacity-85"
							>
								View poem
							</Link>
						</div>

						{poem.title.trim().length > 0 && (
							<h3
								lang={poem.language}
								dir={poemDirection(poem.language)}
								className={`bidi-plaintext text-lg font-semibold text-ink ${poemTitleFontClass(poem.language)}`}
							>
								{poem.title}
							</h3>
						)}

						<p
							lang={poem.language}
							dir={poemDirection(poem.language)}
							className={`bidi-plaintext whitespace-pre-wrap text-sm text-ink ${poemFontClass(poem.language)}`}
						>
							{poem.contentExcerpt}
						</p>

						<div className="flex flex-wrap items-center gap-2 text-xs text-muted">
							<span>Author:</span>
							{poemAuthor?.username ? (
								<>
									<Link
										to={`/u/${poemAuthor.username}`}
										className="font-medium text-ink underline decoration-hairline underline-offset-4 hover:text-accent"
									>
										@{poemAuthor.username}
									</Link>
									{poemAuthor.status === "suspended" && (
										<span className="rounded-full border border-danger/40 bg-surface px-2 py-0.5 text-[11px] font-semibold text-danger">
											Suspended
										</span>
									)}
								</>
							) : (
								<span className="font-medium text-ink">Deleted user</span>
							)}
						</div>
					</div>
				) : comment ? (
					<div className="space-y-3">
						<div className="flex flex-wrap items-center justify-between gap-2">
							<div className="flex flex-wrap items-center gap-2 text-xs">
								<span
									className={[
										"rounded-full border px-2.5 py-0.5 font-semibold",
										comment.isHidden
											? "border-warning/40 bg-surface text-warning"
											: "border-success/40 bg-surface text-success",
									].join(" ")}
								>
									{comment.isHidden ? "Hidden" : "Visible"}
								</span>
								{comment.isDeletedAuthor && (
									<span className="rounded-full border border-hairline bg-surface px-2.5 py-0.5 font-medium text-muted">
										Anonymized
									</span>
								)}
							</div>
							<Link
								to={`/p/${comment.poemId}`}
								className="inline-flex min-h-11 items-center text-xs font-medium text-accent underline decoration-hairline underline-offset-4 hover:opacity-85"
							>
								View poem
							</Link>
						</div>

						<p className="bidi-plaintext whitespace-pre-wrap text-sm leading-relaxed text-ink">
							{comment.content}
						</p>

						<div className="flex flex-wrap items-center gap-2 text-xs text-muted">
							<span>Author:</span>
							{!comment.isDeletedAuthor && commentAuthor?.username ? (
								<>
									<Link
										to={`/u/${commentAuthor.username}`}
										className="font-medium text-ink underline decoration-hairline underline-offset-4 hover:text-accent"
									>
										@{commentAuthor.username}
									</Link>
									{commentAuthor.status === "suspended" && (
										<span className="rounded-full border border-danger/40 bg-surface px-2 py-0.5 text-[11px] font-semibold text-danger">
											Suspended
										</span>
									)}
								</>
							) : (
								<span className="font-medium text-ink">Deleted user</span>
							)}
						</div>
					</div>
				) : targetUser ? (
					<div className="flex flex-wrap items-center justify-between gap-3">
						<div className="min-w-0 space-y-1">
							<div className="flex flex-wrap items-center gap-2">
								<p className="bidi-plaintext text-base font-semibold text-ink">
									{targetUser.displayName}
								</p>
								<span className="text-xs text-muted">
									@{targetUser.username}
								</span>
							</div>
							<div className="flex flex-wrap items-center gap-2 text-xs">
								<span className="rounded-full border border-hairline bg-surface px-2.5 py-0.5 font-medium capitalize text-muted">
									Role: {targetUser.role}
								</span>
								<span
									className={[
										"rounded-full border px-2.5 py-0.5 font-semibold capitalize",
										targetUser.status === "suspended"
											? "border-danger/40 bg-surface text-danger"
											: "border-success/40 bg-surface text-success",
									].join(" ")}
								>
									{targetUser.status}
								</span>
								<span className="text-muted">
									{targetUser.poemsCount}{" "}
									{targetUser.poemsCount === 1 ? "poem" : "poems"}
								</span>
							</div>
						</div>
						<Link
							to={`/u/${targetUser.username}`}
							className="inline-flex min-h-11 items-center text-xs font-medium text-accent underline decoration-hairline underline-offset-4 hover:opacity-85"
						>
							View profile
						</Link>
					</div>
				) : (
					<p className="text-sm font-medium text-muted">
						Target details unavailable.
					</p>
				)}
			</div>

			{report.status !== "open" && (
				<div className="space-y-1 rounded-lg border border-hairline bg-canvas px-3.5 py-2.5 text-xs text-muted">
					<div className="flex flex-wrap items-center justify-between gap-2">
						<span>
							{report.status === "resolved" ? "Resolved" : "Dismissed"} by{" "}
							<span className="font-medium text-ink">
								{resolvedBy?.username
									? `@${resolvedBy.username}`
									: "Deleted admin"}
							</span>
						</span>
						{report.resolvedAt && (
							<time dateTime={report.resolvedAt}>
								{formatAdminTimestamp(report.resolvedAt)}
							</time>
						)}
					</div>
					{report.resolutionNote.trim().length > 0 && (
						<p className="bidi-plaintext text-sm text-ink">
							{report.resolutionNote}
						</p>
					)}
				</div>
			)}

			<footer className="flex flex-wrap items-center justify-between gap-2 pt-1">
				<div className="flex flex-wrap items-center gap-2">
					{poem && (
						<button
							type="button"
							onClick={() =>
								onAction({
									kind: "setPoemVisibility",
									poemId: poem.id,
									isHidden: !poem.isHidden,
									poemTitle: poem.title,
									reportId: report.id,
								})
							}
							className="inline-flex min-h-11 min-w-11 items-center justify-center rounded-lg border border-hairline bg-subtle px-3.5 text-xs font-medium text-ink transition-colors hover:border-accent"
						>
							{poem.isHidden ? "Unhide Poem" : "Hide Poem"}
						</button>
					)}

					{comment && (
						<button
							type="button"
							onClick={() =>
								onAction({
									kind: "setCommentVisibility",
									commentId: comment.id,
									isHidden: !comment.isHidden,
									reportId: report.id,
								})
							}
							className="inline-flex min-h-11 min-w-11 items-center justify-center rounded-lg border border-hairline bg-subtle px-3.5 text-xs font-medium text-ink transition-colors hover:border-accent"
						>
							{comment.isHidden ? "Unhide Comment" : "Hide Comment"}
						</button>
					)}

					{canModerateUser && actionableUser && (
						<button
							type="button"
							onClick={() =>
								onAction({
									kind: "setUserStatus",
									userId: actionableUser.id,
									username: actionableUser.username,
									status: isUserSuspended ? "active" : "suspended",
									reportId: report.id,
								})
							}
							className={[
								"inline-flex min-h-11 min-w-11 items-center justify-center rounded-lg border px-3.5 text-xs font-medium transition-colors",
								isUserSuspended
									? "border-success/40 bg-subtle text-success hover:border-success"
									: "border-danger/40 bg-subtle text-danger hover:border-danger",
							].join(" ")}
						>
							{isUserSuspended ? "Unsuspend User" : "Suspend User"}
						</button>
					)}
				</div>

				{report.status === "open" && (
					<div className="flex flex-wrap items-center gap-2">
						<button
							type="button"
							onClick={() =>
								onAction({
									kind: "resolveReport",
									reportId: report.id,
									resolution: "dismissed",
									targetSummary,
								})
							}
							className="inline-flex min-h-11 min-w-11 items-center justify-center rounded-lg border border-hairline bg-surface px-3.5 text-xs font-medium text-ink transition-colors hover:border-accent"
						>
							Dismiss
						</button>
						<button
							type="button"
							onClick={() =>
								onAction({
									kind: "resolveReport",
									reportId: report.id,
									resolution: "resolved",
									targetSummary,
								})
							}
							className="inline-flex min-h-11 min-w-11 items-center justify-center rounded-lg bg-accent px-3.5 text-xs font-medium text-surface transition-opacity hover:opacity-90"
						>
							Resolve
						</button>
					</div>
				)}
			</footer>
		</article>
	);
}
