import {
	poemCanvasFontFamily,
	poemDirection,
	poemLineHeightRatio,
	poemTitleLineHeightRatio,
} from "./poetry";

export type ShareCardAspect = "portrait" | "landscape";
export type ShareCardTheme = "parchment" | "charcoal";

export interface ShareCardDimensions {
	width: number;
	height: number;
	label: string;
}

export const SHARE_CARD_DIMENSIONS: Record<
	ShareCardAspect,
	ShareCardDimensions
> = {
	portrait: { width: 1080, height: 1350, label: "Portrait 4:5 (1080×1350)" },
	landscape: { width: 1200, height: 630, label: "Landscape (1200×630)" },
};

interface CanvasPalette {
	canvas: string;
	surface: string;
	border: string;
	ink: string;
	muted: string;
	accent: string;
}

const CANVAS_PALETTES: Record<ShareCardTheme, CanvasPalette> = {
	parchment: {
		canvas: "#FAF7F0",
		surface: "#FFFFFF",
		border: "#E4DDD0",
		ink: "#1C1917",
		muted: "#57534E",
		accent: "#8C2D38",
	},
	charcoal: {
		canvas: "#121110",
		surface: "#1B1917",
		border: "#2E2A26",
		ink: "#F2EDE4",
		muted: "#A8A29E",
		accent: "#D49A5A",
	},
};

export interface RenderPoemCardOptions {
	title: string;
	lines: string[];
	language: string;
	authorDisplayName: string;
	authorUsername: string;
	aspect: ShareCardAspect;
	theme: ShareCardTheme;
	directionOverride?: "rtl" | "ltr";
}

export async function waitForPoemFonts(
	language: string,
	sampleText?: string,
): Promise<void> {
	if (typeof document === "undefined" || !("fonts" in document)) {
		return;
	}
	const fontSet = document.fonts;
	if (!fontSet) {
		return;
	}
	const scriptFont = poemCanvasFontFamily(language);
	const targets = [
		'600 42px "Playfair Display"',
		'600 24px "Manrope"',
		'400 24px "Manrope"',
		`600 42px ${scriptFont}`,
		`400 32px ${scriptFont}`,
	];
	const trimmedSample = sampleText?.trim();
	try {
		if (typeof fontSet.load === "function") {
			await Promise.allSettled(
				targets.map((spec) =>
					trimmedSample
						? fontSet.load(spec, trimmedSample)
						: fontSet.load(spec),
				),
			);
		}
		await fontSet.ready;
	} catch {
		// Ignore font preload errors in headless/test environments.
	}
}

function wrapLine(
	ctx: CanvasRenderingContext2D,
	text: string,
	maxWidth: number,
): string[] {
	if (text.trim() === "") {
		return [""];
	}
	const words = text.split(/\s+/);
	const wrapped: string[] = [];
	let current = "";

	for (const word of words) {
		const candidate = current ? `${current} ${word}` : word;
		if (ctx.measureText(candidate).width <= maxWidth) {
			current = candidate;
			continue;
		}
		if (current) {
			wrapped.push(current);
			current = "";
		}
		if (ctx.measureText(word).width <= maxWidth) {
			current = word;
			continue;
		}
		let chunk = "";
		for (const char of Array.from(word)) {
			const nextChunk = chunk + char;
			if (chunk && ctx.measureText(nextChunk).width > maxWidth) {
				wrapped.push(chunk);
				chunk = char;
			} else {
				chunk = nextChunk;
			}
		}
		current = chunk;
	}

	if (current) {
		wrapped.push(current);
	}
	return wrapped.length > 0 ? wrapped : [""];
}

function computeBodyLayout(
	ctx: CanvasRenderingContext2D,
	lines: string[],
	language: string,
	maxWidth: number,
	availableHeight: number,
	aspect: ShareCardAspect,
): { fontSize: number; lineHeight: number; wrappedLines: string[] } {
	const fontFamily = poemCanvasFontFamily(language);
	const ratio = poemLineHeightRatio(language);
	const initialSize =
		aspect === "portrait"
			? language === "ur"
				? 32
				: 34
			: language === "ur"
				? 24
				: 26;
	const minSize = aspect === "portrait" ? 18 : 15;

	for (let size = initialSize; size >= minSize; size -= 2) {
		ctx.font = `400 ${size}px ${fontFamily}`;
		const wrappedLines: string[] = [];
		for (const line of lines) {
			wrappedLines.push(...wrapLine(ctx, line, maxWidth));
		}
		const lineHeight = Math.round(size * ratio);
		const totalHeight = wrappedLines.length * lineHeight;
		if (totalHeight <= availableHeight || size === minSize) {
			return { fontSize: size, lineHeight, wrappedLines };
		}
	}

	return {
		fontSize: minSize,
		lineHeight: Math.round(minSize * ratio),
		wrappedLines: lines,
	};
}

export function renderPoemCardToCanvas(
	canvas: HTMLCanvasElement,
	options: RenderPoemCardOptions,
): void {
	const { width, height } = SHARE_CARD_DIMENSIONS[options.aspect];
	canvas.width = width;
	canvas.height = height;

	const ctx = canvas.getContext("2d");
	if (!ctx) {
		throw new Error("Canvas 2D context unavailable.");
	}

	const palette = CANVAS_PALETTES[options.theme];
	const dir = options.directionOverride ?? poemDirection(options.language);
	const outerPad = options.aspect === "portrait" ? 56 : 36;
	const innerPadX = options.aspect === "portrait" ? 72 : 56;
	const innerPadY = options.aspect === "portrait" ? 72 : 42;
	const cardX = outerPad;
	const cardY = outerPad;
	const cardW = width - outerPad * 2;
	const cardH = height - outerPad * 2;
	const contentW = cardW - innerPadX * 2;
	const contentLeft = cardX + innerPadX;
	const contentRight = cardX + cardW - innerPadX;
	const textAnchorX = dir === "rtl" ? contentRight : contentLeft;

	// Outer parchment/charcoal canvas
	ctx.fillStyle = palette.canvas;
	ctx.fillRect(0, 0, width, height);

	// Inner framed surface
	ctx.fillStyle = palette.surface;
	ctx.fillRect(cardX, cardY, cardW, cardH);
	ctx.strokeStyle = palette.border;
	ctx.lineWidth = 2;
	ctx.strokeRect(cardX, cardY, cardW, cardH);

	// Top editorial accent rule
	ctx.fillStyle = palette.accent;
	ctx.fillRect(cardX, cardY, cardW, 6);

	ctx.textBaseline = "top";
	ctx.direction = dir;
	ctx.textAlign = dir === "rtl" ? "right" : "left";

	// Title
	const titleFontSize = options.aspect === "portrait" ? 42 : 30;
	const scriptFallback = poemCanvasFontFamily(options.language);
	const normalizedLang = options.language.trim().toLowerCase();
	const isNonLatinTitle =
		normalizedLang === "ur" ||
		normalizedLang === "ar" ||
		normalizedLang === "bn";
	ctx.font = isNonLatinTitle
		? `600 ${titleFontSize}px ${scriptFallback}`
		: `600 ${titleFontSize}px "Playfair Display", ${scriptFallback}`;
	ctx.fillStyle = palette.ink;

	const wrappedTitle = wrapLine(
		ctx,
		options.title.trim() || "Untitled",
		contentW,
	).slice(0, 2);
	const titleLineHeight = Math.round(
		titleFontSize * poemTitleLineHeightRatio(options.language),
	);
	let cursorY = cardY + innerPadY;
	for (const titleLine of wrappedTitle) {
		ctx.fillText(titleLine, textAnchorX, cursorY, contentW);
		cursorY += titleLineHeight;
	}

	// Subtle divider under title
	cursorY += options.aspect === "portrait" ? 18 : 10;
	ctx.fillStyle = palette.border;
	ctx.fillRect(dir === "rtl" ? contentRight - 96 : contentLeft, cursorY, 96, 2);
	cursorY += options.aspect === "portrait" ? 30 : 18;

	// Footer geometry
	const footerHeight = options.aspect === "portrait" ? 96 : 64;
	const footerTop = cardY + cardH - innerPadY - footerHeight;
	const bodyAvailableHeight = Math.max(80, footerTop - cursorY - 20);

	// Body lines
	const layout = computeBodyLayout(
		ctx,
		options.lines,
		options.language,
		contentW,
		bodyAvailableHeight,
		options.aspect,
	);
	const bodyFontFamily = poemCanvasFontFamily(options.language);
	ctx.font = `400 ${layout.fontSize}px ${bodyFontFamily}`;
	ctx.fillStyle = palette.ink;

	for (const line of layout.wrappedLines) {
		if (cursorY + layout.lineHeight > footerTop - 8) {
			break;
		}
		if (line.trim() !== "") {
			ctx.fillText(line, textAnchorX, cursorY, contentW);
		}
		cursorY += layout.lineHeight;
	}

	// Footer divider
	ctx.fillStyle = palette.border;
	ctx.fillRect(contentLeft, footerTop, contentW, 1);

	const footerTextY = footerTop + (options.aspect === "portrait" ? 26 : 16);
	const authorFontSize = options.aspect === "portrait" ? 24 : 20;
	const handleFontSize = options.aspect === "portrait" ? 18 : 16;

	// Poet identity (always readable in its own alignment)
	ctx.direction = "ltr";
	ctx.textAlign = "left";
	ctx.fillStyle = palette.ink;
	ctx.font = `600 ${authorFontSize}px "Manrope", sans-serif`;
	ctx.fillText(
		options.authorDisplayName,
		contentLeft,
		footerTextY,
		contentW * 0.68,
	);

	ctx.fillStyle = palette.muted;
	ctx.font = `400 ${handleFontSize}px "Manrope", sans-serif`;
	ctx.fillText(
		`@${options.authorUsername}`,
		contentLeft,
		footerTextY + authorFontSize + 8,
		contentW * 0.68,
	);

	// Subtle Qafia footer mark
	ctx.textAlign = "right";
	ctx.fillStyle = palette.accent;
	ctx.font = `600 ${authorFontSize}px "Playfair Display", serif`;
	ctx.fillText("qafia", contentRight, footerTextY);

	ctx.fillStyle = palette.muted;
	ctx.font = `400 15px "Manrope", sans-serif`;
	ctx.fillText("qafia.app", contentRight, footerTextY + authorFontSize + 8);
}

export function exportPoemCardPng(canvas: HTMLCanvasElement): Promise<Blob> {
	return new Promise((resolve, reject) => {
		if (typeof canvas.toBlob !== "function") {
			reject(new Error("Canvas PNG export is unavailable in this browser."));
			return;
		}
		canvas.toBlob((blob) => {
			if (!blob) {
				reject(new Error("Unable to generate PNG image from canvas."));
				return;
			}
			resolve(blob);
		}, "image/png");
	});
}
