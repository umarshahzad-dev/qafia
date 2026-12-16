import type { Poem } from "@qafia/api-client";
import { useEffect, useId, useMemo, useRef, useState } from "react";
import {
	SHARE_CARD_DIMENSIONS,
	type ShareCardAspect,
	type ShareCardTheme,
	exportPoemCardPng,
	renderPoemCardToCanvas,
	waitForPoemFonts,
} from "../../shared/poemCardCanvas";
import {
	getDefaultExcerptRange,
	getExcerptLines,
	getPoemLines,
} from "../../shared/poetry";
import { FormAlert } from "../auth/AuthPrimitives";

const MAX_SHARE_LINES = 12;

export interface ShareCardModalProps {
	poem: Poem;
	onClose: () => void;
}

export function ShareCardModal({ poem, onClose }: ShareCardModalProps) {
	const titleId = useId();
	const startId = useId();
	const endId = useId();
	const canvasRef = useRef<HTMLCanvasElement | null>(null);

	const totalLines = useMemo(
		() => Math.max(1, getPoemLines(poem.content).length),
		[poem.content],
	);
	const defaultRange = useMemo(
		() => getDefaultExcerptRange(poem.content, MAX_SHARE_LINES),
		[poem.content],
	);

	const [aspect, setAspect] = useState<ShareCardAspect>("portrait");
	const [theme, setTheme] = useState<ShareCardTheme>("parchment");
	const [startLine, setStartLine] = useState<number>(defaultRange.startLine);
	const [endLine, setEndLine] = useState<number>(defaultRange.endLine);
	const [renderError, setRenderError] = useState<string | null>(null);
	const [exporting, setExporting] = useState(false);

	useEffect(() => {
		setStartLine(defaultRange.startLine);
		setEndLine(defaultRange.endLine);
	}, [defaultRange]);

	useEffect(() => {
		function handleKeyDown(event: KeyboardEvent) {
			if (event.key === "Escape") {
				onClose();
			}
		}
		window.addEventListener("keydown", handleKeyDown);
		return () => window.removeEventListener("keydown", handleKeyDown);
	}, [onClose]);

	const excerptLines = useMemo(
		() => getExcerptLines(poem.content, startLine, endLine, MAX_SHARE_LINES),
		[poem.content, startLine, endLine],
	);

	useEffect(() => {
		let cancelled = false;
		async function drawPreview() {
			const canvas = canvasRef.current;
			if (!canvas) {
				return;
			}
			setRenderError(null);
			const sampleText = `${poem.title} ${excerptLines.join(" ")}`.trim();
			await waitForPoemFonts(poem.language, sampleText);
			if (cancelled) {
				return;
			}
			try {
				renderPoemCardToCanvas(canvas, {
					title: poem.title,
					lines: excerptLines,
					language: poem.language,
					authorDisplayName: poem.author.displayName,
					authorUsername: poem.author.username,
					aspect,
					theme,
				});
			} catch (err) {
				if (!cancelled) {
					setRenderError(
						err instanceof Error
							? err.message
							: "Unable to render share card preview.",
					);
				}
			}
		}
		void drawPreview();
		return () => {
			cancelled = true;
		};
	}, [
		poem.title,
		poem.language,
		poem.author.displayName,
		poem.author.username,
		excerptLines,
		aspect,
		theme,
	]);

	function handleStartChange(rawValue: string) {
		const parsed = Number.parseInt(rawValue, 10);
		if (Number.isNaN(parsed)) {
			return;
		}
		const nextStart = Math.max(1, Math.min(parsed, totalLines));
		const maxAllowedEnd = Math.min(totalLines, nextStart + MAX_SHARE_LINES - 1);
		const nextEnd = Math.max(nextStart, Math.min(endLine, maxAllowedEnd));
		setStartLine(nextStart);
		setEndLine(nextEnd);
	}

	function handleEndChange(rawValue: string) {
		const parsed = Number.parseInt(rawValue, 10);
		if (Number.isNaN(parsed)) {
			return;
		}
		const maxAllowedEnd = Math.min(totalLines, startLine + MAX_SHARE_LINES - 1);
		const nextEnd = Math.max(startLine, Math.min(parsed, maxAllowedEnd));
		setEndLine(nextEnd);
	}

	async function handleDownload() {
		const canvas = canvasRef.current;
		if (!canvas || exporting) {
			return;
		}
		setExporting(true);
		setRenderError(null);
		try {
			const sampleText = `${poem.title} ${excerptLines.join(" ")}`.trim();
			await waitForPoemFonts(poem.language, sampleText);
			renderPoemCardToCanvas(canvas, {
				title: poem.title,
				lines: excerptLines,
				language: poem.language,
				authorDisplayName: poem.author.displayName,
				authorUsername: poem.author.username,
				aspect,
				theme,
			});
			const blob = await exportPoemCardPng(canvas);
			const url = URL.createObjectURL(blob);
			try {
				const link = document.createElement("a");
				const slug =
					poem.title
						.trim()
						.toLowerCase()
						.replace(/[^a-z0-9]+/g, "-")
						.replace(/^-+|-+$/g, "") || "poem";
				link.href = url;
				link.download = `${slug}-qafia-card.png`;
				document.body.appendChild(link);
				link.click();
				link.remove();
			} finally {
				window.setTimeout(() => {
					URL.revokeObjectURL(url);
				}, 1000);
			}
		} catch (err) {
			setRenderError(
				err instanceof Error ? err.message : "Unable to export PNG share card.",
			);
		} finally {
			setExporting(false);
		}
	}

	const maxEndForStart = Math.min(totalLines, startLine + MAX_SHARE_LINES - 1);
	const dimensions = SHARE_CARD_DIMENSIONS[aspect];

	return (
		<div className="fixed inset-0 z-50 flex items-center justify-center bg-ink/50 p-4">
			<dialog
				open
				aria-modal="true"
				aria-labelledby={titleId}
				className="static m-0 max-h-[92vh] w-full max-w-2xl overflow-y-auto rounded-xl border border-hairline bg-surface p-6 text-ink shadow-lg"
			>
				<div className="flex items-start justify-between gap-4 border-b border-hairline pb-4">
					<div>
						<h2
							id={titleId}
							className="font-display text-xl font-semibold text-ink"
						>
							Share Poem Card
						</h2>
						<p className="mt-0.5 text-xs text-muted">
							Export a high-resolution PNG card for social sharing.
						</p>
					</div>
					<button
						type="button"
						onClick={onClose}
						aria-label="Close share card dialog"
						className="inline-flex min-h-11 min-w-11 items-center justify-center rounded-lg border border-hairline bg-subtle px-3 text-sm font-medium text-ink transition-colors hover:border-accent"
					>
						Close
					</button>
				</div>

				<div className="mt-5 grid gap-6 md:grid-cols-[240px_1fr]">
					<div className="space-y-5">
						<fieldset className="space-y-2 border-0 p-0">
							<legend className="text-xs font-semibold uppercase tracking-wider text-muted">
								Aspect ratio
							</legend>
							<div className="grid grid-cols-1 gap-2">
								{(["portrait", "landscape"] as const).map((option) => (
									<button
										key={option}
										type="button"
										aria-pressed={aspect === option}
										onClick={() => setAspect(option)}
										className={[
											"min-h-11 rounded-lg border px-3 py-2 text-left text-xs font-medium transition-colors",
											aspect === option
												? "border-accent bg-subtle text-accent"
												: "border-hairline bg-canvas text-ink hover:border-accent/60",
										].join(" ")}
									>
										{SHARE_CARD_DIMENSIONS[option].label}
									</button>
								))}
							</div>
						</fieldset>

						<fieldset className="space-y-2 border-0 p-0">
							<legend className="text-xs font-semibold uppercase tracking-wider text-muted">
								Card theme
							</legend>
							<div className="grid grid-cols-2 gap-2">
								<button
									type="button"
									aria-pressed={theme === "parchment"}
									onClick={() => setTheme("parchment")}
									className={[
										"min-h-11 rounded-lg border px-3 py-2 text-xs font-medium transition-colors",
										theme === "parchment"
											? "border-accent bg-subtle text-accent"
											: "border-hairline bg-canvas text-ink hover:border-accent/60",
									].join(" ")}
								>
									Parchment
								</button>
								<button
									type="button"
									aria-pressed={theme === "charcoal"}
									onClick={() => setTheme("charcoal")}
									className={[
										"min-h-11 rounded-lg border px-3 py-2 text-xs font-medium transition-colors",
										theme === "charcoal"
											? "border-accent bg-subtle text-accent"
											: "border-hairline bg-canvas text-ink hover:border-accent/60",
									].join(" ")}
								>
									Charcoal Ink
								</button>
							</div>
						</fieldset>

						<div className="space-y-2">
							<p className="text-xs font-semibold uppercase tracking-wider text-muted">
								Excerpt lines (max {MAX_SHARE_LINES})
							</p>
							<div className="grid grid-cols-2 gap-2">
								<div>
									<label htmlFor={startId} className="block text-xs text-muted">
										Start line
									</label>
									<input
										id={startId}
										type="number"
										min={1}
										max={totalLines}
										value={startLine}
										onChange={(e) => handleStartChange(e.target.value)}
										className="mt-1 min-h-11 w-full rounded-lg border border-hairline bg-subtle px-3 py-2 text-sm text-ink focus:border-accent focus:outline-none"
									/>
								</div>
								<div>
									<label htmlFor={endId} className="block text-xs text-muted">
										End line
									</label>
									<input
										id={endId}
										type="number"
										min={startLine}
										max={maxEndForStart}
										value={endLine}
										onChange={(e) => handleEndChange(e.target.value)}
										className="mt-1 min-h-11 w-full rounded-lg border border-hairline bg-subtle px-3 py-2 text-sm text-ink focus:border-accent focus:outline-none"
									/>
								</div>
							</div>
							<p className="text-[11px] text-muted">
								Lines {startLine}–{endLine} of {totalLines} (capped at{" "}
								{MAX_SHARE_LINES} lines per card).
							</p>
						</div>

						<button
							type="button"
							disabled={exporting}
							onClick={() => void handleDownload()}
							className="inline-flex min-h-11 w-full items-center justify-center rounded-lg bg-accent px-4 py-2.5 text-sm font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-60"
						>
							{exporting ? "Exporting PNG..." : "Download PNG"}
						</button>
					</div>

					<div className="space-y-3">
						{renderError && (
							<FormAlert variant="error">{renderError}</FormAlert>
						)}

						<div className="flex items-center justify-center rounded-xl border border-hairline bg-canvas p-3">
							<canvas
								ref={canvasRef}
								width={dimensions.width}
								height={dimensions.height}
								aria-label={`Share card preview for ${poem.title}`}
								className="max-h-[380px] w-auto max-w-full rounded-lg border border-hairline object-contain"
							/>
						</div>
						<p className="text-center text-xs text-muted">
							Output size: {dimensions.width} × {dimensions.height} px (PNG)
						</p>
					</div>
				</div>
			</dialog>
		</div>
	);
}
