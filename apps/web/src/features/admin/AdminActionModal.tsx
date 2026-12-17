import { type FormEvent, useEffect, useId, useRef, useState } from "react";
import {
	FieldError,
	FormAlert,
	INPUT_CLASS,
	mapFieldErrors,
} from "../auth/AuthPrimitives";
import { ModalFrame } from "../social/ModalFrame";
import {
	ADMIN_MAX_REASON_LENGTH,
	type AdminApiError,
	countReasonChars,
} from "./adminApi";

export type AdminActionConfig =
	| {
			kind: "resolveReport";
			reportId: string;
			resolution: "resolved" | "dismissed";
			targetSummary: string;
	  }
	| {
			kind: "setPoemVisibility";
			poemId: string;
			isHidden: boolean;
			poemTitle: string;
			reportId?: string;
	  }
	| {
			kind: "setCommentVisibility";
			commentId: string;
			isHidden: boolean;
			reportId?: string;
	  }
	| {
			kind: "setUserStatus";
			userId: string;
			username: string;
			status: "active" | "suspended";
			reportId?: string;
	  };

export interface AdminActionModalProps {
	action: AdminActionConfig;
	isPending: boolean;
	serverError: AdminApiError | null;
	onConfirm: (reason: string) => void | Promise<void>;
	onClose: () => void;
}

interface ActionCopy {
	title: string;
	summary: string;
	submitLabel: string;
	pendingLabel: string;
	isDestructive: boolean;
}

function getActionCopy(action: AdminActionConfig): ActionCopy {
	switch (action.kind) {
		case "resolveReport":
			return action.resolution === "resolved"
				? {
						title: "Resolve Report",
						summary: `Mark report on ${action.targetSummary} as resolved.`,
						submitLabel: "Confirm Resolve",
						pendingLabel: "Resolving...",
						isDestructive: false,
					}
				: {
						title: "Dismiss Report",
						summary: `Mark report on ${action.targetSummary} as dismissed.`,
						submitLabel: "Confirm Dismiss",
						pendingLabel: "Dismissing...",
						isDestructive: false,
					};
		case "setPoemVisibility":
			return action.isHidden
				? {
						title: "Hide Poem",
						summary: `Hide "${action.poemTitle || "Untitled poem"}" from public feeds, search, and reader pages.`,
						submitLabel: "Hide Poem",
						pendingLabel: "Hiding...",
						isDestructive: true,
					}
				: {
						title: "Unhide Poem",
						summary: `Restore visibility for "${action.poemTitle || "Untitled poem"}".`,
						submitLabel: "Unhide Poem",
						pendingLabel: "Restoring...",
						isDestructive: false,
					};
		case "setCommentVisibility":
			return action.isHidden
				? {
						title: "Hide Comment",
						summary: "Hide this comment from public poem discussions.",
						submitLabel: "Hide Comment",
						pendingLabel: "Hiding...",
						isDestructive: true,
					}
				: {
						title: "Unhide Comment",
						summary: "Restore visibility for this comment.",
						submitLabel: "Unhide Comment",
						pendingLabel: "Restoring...",
						isDestructive: false,
					};
		case "setUserStatus":
			return action.status === "suspended"
				? {
						title: "Suspend User",
						summary: `Suspend @${action.username} from signing in or interacting on Qafia.`,
						submitLabel: "Suspend User",
						pendingLabel: "Suspending...",
						isDestructive: true,
					}
				: {
						title: "Unsuspend User",
						summary: `Restore active account status for @${action.username}.`,
						submitLabel: "Unsuspend User",
						pendingLabel: "Restoring...",
						isDestructive: false,
					};
	}
}

export function AdminActionModal({
	action,
	isPending,
	serverError,
	onConfirm,
	onClose,
}: AdminActionModalProps) {
	const reasonId = useId();
	const counterId = useId();
	const reasonErrId = useId();
	const textareaRef = useRef<HTMLTextAreaElement | null>(null);

	const [reason, setReason] = useState("");
	const [validationError, setValidationError] = useState<string | undefined>(
		undefined,
	);

	useEffect(() => {
		textareaRef.current?.focus();
	}, []);

	const copy = getActionCopy(action);
	const charCount = countReasonChars(reason);
	const serverFieldErrors = mapFieldErrors(serverError?.fields);
	const reasonError = validationError ?? serverFieldErrors.reason;
	const describedBy = reasonError ? `${counterId} ${reasonErrId}` : counterId;

	function handleSubmit(event: FormEvent<HTMLFormElement>) {
		event.preventDefault();
		if (isPending) {
			return;
		}
		const trimmed = reason.trim();
		const count = countReasonChars(trimmed);
		if (count < 1) {
			setValidationError("Enter a moderation reason (1–500 characters).");
			return;
		}
		if (count > ADMIN_MAX_REASON_LENGTH) {
			setValidationError(
				`Reason must be ${ADMIN_MAX_REASON_LENGTH} characters or fewer.`,
			);
			return;
		}
		setValidationError(undefined);
		void onConfirm(trimmed);
	}

	return (
		<ModalFrame title={copy.title} onClose={onClose}>
			<form onSubmit={handleSubmit} noValidate className="space-y-4">
				<p className="bidi-plaintext text-sm leading-relaxed text-muted">
					{copy.summary}
				</p>

				{action.kind === "setUserStatus" && action.status === "suspended" && (
					<FormAlert variant="warning">
						Suspending @{action.username} immediately revokes all active refresh
						sessions and closes live SSE notification streams.
					</FormAlert>
				)}

				{serverError && (
					<FormAlert variant="error">{serverError.message}</FormAlert>
				)}

				<div>
					<div className="flex items-center justify-between gap-2">
						<label
							htmlFor={reasonId}
							className="block text-sm font-medium text-ink"
						>
							Moderation reason
						</label>
						<span
							id={counterId}
							className={[
								"text-xs font-medium",
								charCount > ADMIN_MAX_REASON_LENGTH
									? "text-danger"
									: "text-muted",
							].join(" ")}
						>
							{charCount}/{ADMIN_MAX_REASON_LENGTH}
						</span>
					</div>
					<textarea
						ref={textareaRef}
						id={reasonId}
						name="reason"
						rows={4}
						value={reason}
						onChange={(event) => {
							setReason(event.target.value);
							if (validationError) {
								setValidationError(undefined);
							}
						}}
						placeholder="Record why this moderation action is being taken..."
						aria-invalid={Boolean(reasonError)}
						aria-describedby={describedBy}
						className={`${INPUT_CLASS} mt-1.5 min-h-24 resize-y`}
					/>
					<FieldError id={reasonErrId} message={reasonError} />
				</div>

				<div className="flex flex-wrap items-center justify-end gap-2 pt-2">
					<button
						type="button"
						onClick={onClose}
						disabled={isPending}
						className="inline-flex min-h-11 min-w-11 items-center justify-center rounded-lg border border-hairline bg-subtle px-4 text-sm font-medium text-ink transition-colors hover:border-accent disabled:opacity-60"
					>
						Cancel
					</button>
					<button
						type="submit"
						disabled={isPending}
						className={[
							"inline-flex min-h-11 min-w-11 items-center justify-center rounded-lg px-4 text-sm font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-60",
							copy.isDestructive ? "bg-danger" : "bg-accent",
						].join(" ")}
					>
						{isPending ? copy.pendingLabel : copy.submitLabel}
					</button>
				</div>
			</form>
		</ModalFrame>
	);
}
