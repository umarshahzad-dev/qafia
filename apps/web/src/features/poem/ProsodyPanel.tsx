import type { ProsodyResult } from "@qafia/api-client";
import { useState } from "react";
import {
	DEFAULT_LANGUAGE_NAMES,
	poemDirection,
	poemFontClass,
	withStableKeys,
} from "../../shared/poetry";

export interface ProsodyPanelProps {
	prosody?: ProsodyResult | null;
	isLoading?: boolean;
	error?: string | null;
	title?: string;
}

const SYSTEM_LABELS: Record<string, string> = {
	syllable_rhyme: "Syllable & Rhyme",
	radif_qafia: "Radif & Qafia",
	hece: "Hece Meter",
	matra: "Matra Meter",
	qafiya_rawi: "Arabic Qafiya & Rawi",
	pending_m2: "Arabic Prosody (Legacy)",
};

export function ProsodyPanel({
	prosody,
	isLoading = false,
	error = null,
	title = "Prosody breakdown",
}: ProsodyPanelProps) {
	const [showSyllables, setShowSyllables] = useState(false);

	const syllables = (prosody?.meter?.syllablesPerLine ?? []).reduce<
		Array<{ line: number; count: number }>
	>((acc, count) => {
		acc.push({ line: acc.length + 1, count });
		return acc;
	}, []);
	const qafiaStems = withStableKeys(prosody?.qafiaStems ?? []);
	const uyakStems = withStableKeys(prosody?.uyakStems ?? []);
	const lang = prosody?.language ?? "en";
	const dir = poemDirection(lang);
	const scriptClass = poemFontClass(lang);
	const systemLabel = prosody
		? (SYSTEM_LABELS[prosody.meter.system] ?? prosody.meter.system)
		: "";

	return (
		<section
			aria-label={title}
			className="rounded-xl border border-hairline bg-surface p-5"
		>
			<div className="flex flex-wrap items-center justify-between gap-2 border-b border-hairline pb-3">
				<div>
					<h2 className="text-xs font-semibold uppercase tracking-wider text-muted">
						{title}
					</h2>
					{prosody && (
						<p className="mt-0.5 text-xs text-muted">
							{DEFAULT_LANGUAGE_NAMES[lang] ?? lang.toUpperCase()} ·{" "}
							{systemLabel}
						</p>
					)}
				</div>
				<div className="flex items-center gap-2">
					{isLoading && (
						<span
							aria-live="polite"
							className="rounded-full border border-hairline bg-subtle px-2.5 py-0.5 text-[11px] font-medium text-muted"
						>
							Analyzing...
						</span>
					)}
					{prosody?.isMatla && (
						<span className="rounded-full border border-success/30 bg-subtle px-2.5 py-0.5 text-xs font-medium text-success">
							Matla
						</span>
					)}
					{prosody?.formHint && (
						<span className="rounded-full border border-accent/30 bg-subtle px-2.5 py-0.5 text-xs font-medium capitalize text-accent">
							{prosody.formHint}
						</span>
					)}
				</div>
			</div>

			{error && (
				<output className="mt-3 block text-xs text-warning">{error}</output>
			)}

			{!prosody ? (
				isLoading ? (
					<div aria-busy="true" className="mt-4 space-y-2.5">
						<div className="h-12 animate-pulse rounded-lg bg-subtle" />
						<div className="h-8 w-2/3 animate-pulse rounded-lg bg-subtle" />
					</div>
				) : (
					<p className="mt-3 text-xs leading-relaxed text-muted">
						Write at least 10 characters to preview deterministic meter, stanza,
						and rhyme structure.
					</p>
				)
			) : (
				<div className="mt-4 space-y-4">
					<dl className="grid grid-cols-3 gap-2.5">
						<div className="rounded-lg border border-hairline bg-canvas px-3 py-2">
							<dt className="text-[11px] uppercase tracking-wide text-muted">
								Lines
							</dt>
							<dd className="mt-0.5 text-base font-semibold text-ink">
								{prosody.lineCount}
							</dd>
						</div>
						<div className="rounded-lg border border-hairline bg-canvas px-3 py-2">
							<dt className="text-[11px] uppercase tracking-wide text-muted">
								Stanzas
							</dt>
							<dd className="mt-0.5 text-base font-semibold text-ink">
								{prosody.stanzaCount}
							</dd>
						</div>
						<div className="rounded-lg border border-hairline bg-canvas px-3 py-2">
							<dt className="text-[11px] uppercase tracking-wide text-muted">
								Rhyme
							</dt>
							<dd className="mt-0.5 truncate font-mono text-sm font-semibold text-ink">
								{prosody.rhymeScheme || "—"}
							</dd>
						</div>
					</dl>

					{(prosody.meter.pattern || prosody.meter.caesura) && (
						<div className="flex flex-wrap gap-3 rounded-lg border border-hairline bg-canvas px-3.5 py-2.5 text-xs">
							{prosody.meter.pattern && (
								<div>
									<span className="text-muted">Meter pattern: </span>
									<span className="font-semibold text-ink">
										{prosody.meter.pattern}
									</span>
								</div>
							)}
							{prosody.meter.caesura && (
								<div>
									<span className="text-muted">Caesura: </span>
									<span className="font-semibold text-ink">
										{prosody.meter.caesura}
									</span>
								</div>
							)}
						</div>
					)}

					{prosody.rawi && (
						<div className="rounded-lg border border-hairline bg-canvas px-3.5 py-2.5">
							<p className="text-[11px] font-semibold uppercase tracking-wider text-muted">
								Rawi
							</p>
							<p
								lang={lang}
								dir="rtl"
								className={`bidi-plaintext ${scriptClass} mt-1 text-base text-ink`}
							>
								{prosody.rawi}
							</p>
						</div>
					)}

					{prosody.radif && (
						<div className="rounded-lg border border-hairline bg-canvas px-3.5 py-2.5">
							<p className="text-[11px] font-semibold uppercase tracking-wider text-muted">
								Radif
							</p>
							<p
								lang={lang}
								dir={dir}
								className={`bidi-plaintext ${scriptClass} mt-1 text-base text-ink`}
							>
								{prosody.radif}
							</p>
						</div>
					)}

					{qafiaStems.length > 0 && (
						<div>
							<p className="text-[11px] font-semibold uppercase tracking-wider text-muted">
								Qafia stems
							</p>
							<ul dir={dir} className="mt-2 flex flex-wrap gap-1.5">
								{qafiaStems.map((stem) => (
									<li
										key={stem.key}
										lang={lang}
										dir={dir}
										className={`bidi-plaintext ${scriptClass} rounded-full border border-hairline bg-subtle px-3 py-0.5 text-sm text-ink`}
									>
										{stem.value}
									</li>
								))}
							</ul>
						</div>
					)}

					{prosody.redif && (
						<div className="rounded-lg border border-hairline bg-canvas px-3.5 py-2.5">
							<p className="text-[11px] font-semibold uppercase tracking-wider text-muted">
								Redif
							</p>
							<p
								lang={lang}
								dir={dir}
								className="bidi-plaintext mt-1 text-sm font-medium text-ink"
							>
								{prosody.redif}
							</p>
						</div>
					)}

					{uyakStems.length > 0 && (
						<div>
							<p className="text-[11px] font-semibold uppercase tracking-wider text-muted">
								Uyak stems
							</p>
							<ul className="mt-2 flex flex-wrap gap-1.5">
								{uyakStems.map((stem) => (
									<li
										key={stem.key}
										lang={lang}
										dir={dir}
										className="bidi-plaintext rounded-full border border-hairline bg-subtle px-3 py-0.5 text-xs font-medium text-ink"
									>
										{stem.value}
									</li>
								))}
							</ul>
						</div>
					)}

					{syllables.length > 0 && (
						<div className="border-t border-hairline pt-3">
							<button
								type="button"
								aria-expanded={showSyllables}
								onClick={() => setShowSyllables((prev) => !prev)}
								className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-3 py-1.5 text-xs font-medium text-ink transition-colors hover:border-accent"
							>
								{showSyllables
									? "Hide line syllables"
									: `Show line syllables (${syllables.length})`}
							</button>

							{showSyllables && (
								<ol className="mt-3 grid grid-cols-2 gap-1.5 sm:grid-cols-3">
									{syllables.map((item) => (
										<li
											key={item.line}
											className="flex items-center justify-between rounded-md border border-hairline bg-canvas px-2.5 py-1 text-xs"
										>
											<span className="text-muted">Line {item.line}</span>
											<span className="font-mono font-semibold text-ink">
												{item.count}
											</span>
										</li>
									))}
								</ol>
							)}
						</div>
					)}
				</div>
			)}
		</section>
	);
}
