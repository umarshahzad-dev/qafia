import { type ReactNode, useEffect, useId } from "react";

export interface ModalFrameProps {
	title: string;
	onClose: () => void;
	children: ReactNode;
	maxWidthClass?: string;
}

export function ModalFrame({
	title,
	onClose,
	children,
	maxWidthClass = "max-w-lg",
}: ModalFrameProps) {
	const titleId = useId();

	useEffect(() => {
		function handleKeyDown(event: KeyboardEvent) {
			if (event.key === "Escape") {
				onClose();
			}
		}
		window.addEventListener("keydown", handleKeyDown);
		return () => window.removeEventListener("keydown", handleKeyDown);
	}, [onClose]);

	return (
		<div className="fixed inset-0 z-50 flex items-center justify-center bg-ink/50 p-4">
			<dialog
				open
				aria-modal="true"
				aria-labelledby={titleId}
				className={`static m-0 max-h-[90vh] w-full ${maxWidthClass} overflow-y-auto rounded-xl border border-hairline bg-surface p-6 text-ink shadow-lg`}
			>
				<div className="flex items-start justify-between gap-4 border-b border-hairline pb-4">
					<h2
						id={titleId}
						className="font-display text-xl font-semibold text-ink"
					>
						{title}
					</h2>
					<button
						type="button"
						onClick={onClose}
						aria-label="Close dialog"
						className="inline-flex min-h-11 min-w-11 items-center justify-center rounded-lg border border-hairline bg-subtle px-3 text-sm font-medium text-ink transition-colors hover:border-accent"
					>
						Close
					</button>
				</div>
				<div className="mt-5">{children}</div>
			</dialog>
		</div>
	);
}
