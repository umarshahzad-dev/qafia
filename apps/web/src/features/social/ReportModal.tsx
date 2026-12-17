import { type Report, extractApiErrorDetail } from "@qafia/api-client";
import { type FormEvent, useId, useState } from "react";
import { useAuth } from "../../app/auth";
import { useApiClient } from "../../app/providers";
import {
	FieldError,
	FormAlert,
	INPUT_CLASS,
	mapFieldErrors,
} from "../auth/AuthPrimitives";
import { ModalFrame } from "./ModalFrame";
import { SocialGateNotice, checkVerifiedActionGate } from "./socialUtils";

export type ReportTargetType = "user" | "poem" | "comment";
export type ReportReason =
	| "spam"
	| "harassment"
	| "hate_speech"
	| "copyright"
	| "impersonation"
	| "other";

const REPORT_REASONS: readonly { value: ReportReason; label: string }[] = [
	{ value: "spam", label: "Spam or misleading" },
	{ value: "harassment", label: "Harassment or abuse" },
	{ value: "hate_speech", label: "Hate speech" },
	{ value: "copyright", label: "Copyright infringement" },
	{ value: "impersonation", label: "Impersonation" },
	{ value: "other", label: "Other" },
];

const MAX_DETAILS_LENGTH = 500;

export interface ReportModalProps {
	targetType: ReportTargetType;
	targetId: string;
	targetLabel?: string;
	onSubmitted?: (report: Report) => void;
	onClose: () => void;
}

export function ReportModal({
	targetType,
	targetId,
	targetLabel,
	onSubmitted,
	onClose,
}: ReportModalProps) {
	const apiClient = useApiClient();
	const { status, user } = useAuth();

	const reasonId = useId();
	const reasonErrId = useId();
	const detailsId = useId();
	const detailsErrId = useId();

	const [reason, setReason] = useState<ReportReason | "">("");
	const [details, setDetails] = useState("");
	const [submitting, setSubmitting] = useState(false);
	const [alertMessage, setAlertMessage] = useState<string | null>(null);
	const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({});
	const [submittedReport, setSubmittedReport] = useState<Report | null>(null);

	const gate = checkVerifiedActionGate(status, user, false);
	const targetHeading =
		targetType === "user"
			? "Report account"
			: targetType === "poem"
				? "Report poem"
				: "Report comment";

	async function handleSubmit(event: FormEvent<HTMLFormElement>) {
		event.preventDefault();
		if (submitting || gate) {
			return;
		}
		const nextErrors: Record<string, string> = {};
		if (!reason) {
			nextErrors.reason = "Select a reason for this report.";
		}
		const trimmedDetails = details.trim();
		if (trimmedDetails.length > MAX_DETAILS_LENGTH) {
			nextErrors.details = `Details must be ${MAX_DETAILS_LENGTH} characters or fewer.`;
		}
		if (Object.keys(nextErrors).length > 0) {
			setFieldErrors(nextErrors);
			return;
		}

		setSubmitting(true);
		setAlertMessage(null);
		setFieldErrors({});
		try {
			const result = await apiClient.POST("/api/v1/reports", {
				body: {
					targetType,
					targetId,
					reason: reason as ReportReason,
					...(trimmedDetails ? { details: trimmedDetails } : {}),
				},
			});
			if (result.data?.data) {
				setSubmittedReport(result.data.data);
				onSubmitted?.(result.data.data);
				return;
			}
			const detail = extractApiErrorDetail(
				result.error,
				"Unable to submit report right now.",
			);
			setFieldErrors(mapFieldErrors(detail.fields));
			setAlertMessage(detail.message);
		} catch (err) {
			setAlertMessage(
				extractApiErrorDetail(err, "Unable to submit report right now.")
					.message,
			);
		} finally {
			setSubmitting(false);
		}
	}

	return (
		<ModalFrame title={targetHeading} onClose={onClose}>
			{submittedReport ? (
				<div className="space-y-4">
					<FormAlert variant="success">
						Thank you. Your report has been submitted for moderation review.
					</FormAlert>
					<div className="flex justify-end">
						<button
							type="button"
							onClick={onClose}
							className="inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90"
						>
							Done
						</button>
					</div>
				</div>
			) : (
				<form
					onSubmit={(event) => void handleSubmit(event)}
					noValidate
					className="space-y-4"
				>
					{gate && (
						<SocialGateNotice
							reason={gate}
							actionLabel={`report this ${targetType}`}
						/>
					)}

					{targetLabel && (
						<p className="text-xs text-muted">
							Reporting{" "}
							<span className="bidi-plaintext font-medium text-ink">
								{targetLabel}
							</span>
						</p>
					)}

					{alertMessage && (
						<FormAlert variant="error">{alertMessage}</FormAlert>
					)}

					<div>
						<label
							htmlFor={reasonId}
							className="block text-sm font-medium text-ink"
						>
							Reason
						</label>
						<select
							id={reasonId}
							value={reason}
							disabled={submitting || gate !== null}
							aria-invalid={Boolean(fieldErrors.reason)}
							aria-describedby={fieldErrors.reason ? reasonErrId : undefined}
							onChange={(event) =>
								setReason(event.target.value as ReportReason | "")
							}
							className={`${INPUT_CLASS} mt-1.5`}
						>
							<option value="">Select a reason...</option>
							{REPORT_REASONS.map((opt) => (
								<option key={opt.value} value={opt.value}>
									{opt.label}
								</option>
							))}
						</select>
						<FieldError id={reasonErrId} message={fieldErrors.reason} />
					</div>

					<div>
						<div className="flex items-center justify-between gap-2">
							<label
								htmlFor={detailsId}
								className="block text-sm font-medium text-ink"
							>
								Additional details (optional)
							</label>
							<span className="text-xs tabular-nums text-muted">
								{details.length}/{MAX_DETAILS_LENGTH}
							</span>
						</div>
						<textarea
							id={detailsId}
							rows={4}
							maxLength={MAX_DETAILS_LENGTH}
							value={details}
							disabled={submitting || gate !== null}
							aria-invalid={Boolean(fieldErrors.details)}
							aria-describedby={fieldErrors.details ? detailsErrId : undefined}
							onChange={(event) => setDetails(event.target.value)}
							placeholder="Share helpful context for reviewers..."
							className={`${INPUT_CLASS} bidi-plaintext mt-1.5 min-h-24 resize-y`}
						/>
						<FieldError id={detailsErrId} message={fieldErrors.details} />
					</div>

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
							type="submit"
							disabled={submitting || gate !== null}
							className="inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-60"
						>
							{submitting ? "Submitting..." : "Submit report"}
						</button>
					</div>
				</form>
			)}
		</ModalFrame>
	);
}
