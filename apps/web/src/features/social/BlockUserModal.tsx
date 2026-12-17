import { extractApiErrorMessage } from "@qafia/api-client";
import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Link } from "react-router";
import { useAuth } from "../../app/auth";
import { useApiClient } from "../../app/providers";
import { FormAlert } from "../auth/AuthPrimitives";
import { ModalFrame } from "./ModalFrame";
import {
	SocialGateNotice,
	checkVerifiedActionGate,
	invalidateBlockedUserCaches,
} from "./socialUtils";

export interface BlockUserModalProps {
	userId: string;
	username: string;
	displayName: string;
	onBlocked?: () => void;
	onClose: () => void;
}

export function BlockUserModal({
	userId,
	username,
	displayName,
	onBlocked,
	onClose,
}: BlockUserModalProps) {
	const apiClient = useApiClient();
	const { status, user } = useAuth();
	const queryClient = useQueryClient();

	const [submitting, setSubmitting] = useState(false);
	const [errorMessage, setErrorMessage] = useState<string | null>(null);
	const [confirmed, setConfirmed] = useState(false);

	const gate = checkVerifiedActionGate(status, user, true);

	async function handleConfirmBlock() {
		if (submitting || gate) {
			return;
		}
		setSubmitting(true);
		setErrorMessage(null);
		try {
			const result = await apiClient.POST("/api/v1/users/{userId}/block", {
				params: { path: { userId } },
			});
			if (result.error !== undefined) {
				setErrorMessage(
					extractApiErrorMessage(result.error, "Unable to block account."),
				);
				return;
			}
			if (result.response && !result.response.ok) {
				setErrorMessage(
					`Unable to block account (HTTP ${result.response.status}).`,
				);
				return;
			}
			setConfirmed(true);
			onBlocked?.();
			await invalidateBlockedUserCaches(queryClient, username);
		} catch (err) {
			setErrorMessage(extractApiErrorMessage(err, "Unable to block account."));
		} finally {
			setSubmitting(false);
		}
	}

	return (
		<ModalFrame
			title={confirmed ? `Blocked @${username}` : `Block @${username}`}
			onClose={onClose}
		>
			{confirmed ? (
				<div className="space-y-4">
					<FormAlert variant="success">
						You blocked {displayName} (@{username}). Their profile, poems,
						chapbooks, and comments are now hidden from you.
					</FormAlert>
					<div className="flex flex-wrap items-center justify-end gap-2">
						<Link
							to="/settings?tab=blocked"
							onClick={onClose}
							className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-4 py-2 text-sm font-medium text-ink transition-colors hover:border-accent"
						>
							Blocked Users
						</Link>
						<Link
							to="/"
							onClick={onClose}
							className="inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90"
						>
							Back to Home
						</Link>
					</div>
				</div>
			) : (
				<div className="space-y-4">
					{gate && (
						<SocialGateNotice
							reason={gate}
							actionLabel={`block @${username}`}
						/>
					)}

					<p className="text-sm leading-relaxed text-ink">
						Are you sure you want to block{" "}
						<span className="bidi-plaintext font-semibold">{displayName}</span>{" "}
						(<span className="text-muted">@{username}</span>)?
					</p>
					<ul className="list-disc space-y-1.5 pl-5 text-xs leading-relaxed text-muted">
						<li>
							Their profile, poems, chapbooks, and comments will be hidden from
							you, and yours will be hidden from them.
						</li>
						<li>
							Any mutual follows between your accounts will be removed
							immediately.
						</li>
						<li>You can unblock them anytime from Settings.</li>
					</ul>

					{errorMessage && (
						<FormAlert variant="error">{errorMessage}</FormAlert>
					)}

					<div className="flex flex-wrap justify-end gap-2 pt-2">
						<button
							type="button"
							disabled={submitting}
							onClick={onClose}
							className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-4 py-2 text-sm font-medium text-ink transition-colors hover:border-accent disabled:opacity-60"
						>
							Cancel
						</button>
						<button
							type="button"
							disabled={submitting || gate !== null}
							onClick={() => void handleConfirmBlock()}
							className="inline-flex min-h-11 items-center rounded-lg bg-danger px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-60"
						>
							{submitting ? "Blocking..." : `Block @${username}`}
						</button>
					</div>
				</div>
			)}
		</ModalFrame>
	);
}
