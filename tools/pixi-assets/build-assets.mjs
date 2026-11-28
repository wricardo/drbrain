#!/usr/bin/env node
/**
 * Turn a chroma-key sprite sheet from an image model into PixiJS-ready assets.
 *
 * Pipeline:
 *   1. key out the flat background (border flood fill by default) -> RGBA transparency
 *   2. snap pixels: nearest-neighbour resize to the exact grid, hard alpha, despill
 *   3. slice the grid into frame_N.png with a shared, stable crop
 *   4. pack spritesheet.png + spritesheet.json (Pixi JsonHash) with bottom-centre pivots
 *
 * The sheet is treated as authoritative input: this script never invents frames.
 *
 * Usage:
 *   node build-assets.mjs --input raw/van-walk.png --out assets/van --grid 4x1 --frame 64 \
 *     --key FF00FF --tolerance 90 --animation walk --fps 8
 *
 * Run `node build-assets.mjs --help` for every option.
 */
import { mkdir, readFile, rm, writeFile } from 'node:fs/promises';
import { existsSync } from 'node:fs';
import path from 'node:path';
import sharp from 'sharp';
import { packAsync } from 'free-tex-packer-core';

const DEFAULT_KEY = '#FF00FF';

function usage() {
	console.log(`build-assets.mjs — chroma-key -> snap -> slice -> pack

Required
  --input <file>        source sprite sheet (PNG)
  --out <dir>           output directory

Grid
  --grid <CxR|C>        columns x rows (C alone means Cx1)        default 4x1
  --frame <WxH|W>       final cell size in px (W alone means WxW) default 64
  --animation <name>    animation name written into the atlas    default walk
  --fps <n>             recorded in manifest only                default 8

Keying
  --key <hex>           flat background colour                   default #FF00FF
  --no-key              preserve the source alpha and colours
  --tolerance <0-441>   RGB distance still treated as background default 90
  --mode <flood|global> flood keys only background connected to the border,
                        global keys every matching pixel             default flood
  --no-key-guard        drop the magenta-ish check (only distance decides)
  --no-despill          keep magenta fringing on semi-transparent edges
  --alpha-threshold <n> treat alpha below n as fully transparent   default 96

Pixels and packing
  --smooth              keep anti-aliased alpha and bilinear resize
                        (default is pixel-art snapping: nearest + hard alpha)
  --no-trim             keep the full cell; default crops to the shared content box
  --no-bleed            skip edge RGB bleed under transparent pixels
  --no-pack             stop after writing frames/
  --padding <n>         atlas padding between frames               default 2
  --max-size <n>        atlas max width/height                     default 2048
  --help                this text
`);
}

function fail(message) {
	console.error(`build-assets: ${message}`);
	process.exit(1);
}

function parseSize(value, label) {
	const match = /^(\d+)(?:x(\d+))?$/.exec(value ?? '');
	if (!match) fail(`${label} must look like 64 or 64x64, got "${value}"`);
	const w = Number(match[1]);
	const h = Number(match[2] ?? match[1]);
	if (!w || !h) fail(`${label} must be positive, got "${value}"`);
	return { w, h };
}

function parseArgs(argv) {
	const options = {
		input: '',
		out: '',
		cols: 4,
		rows: 1,
		frame: { w: 64, h: 64 },
		animation: 'walk',
		fps: 8,
		key: DEFAULT_KEY,
		keyEnabled: true,
		tolerance: 90,
		mode: 'flood',
		keyGuard: true,
		despill: true,
		alphaThreshold: 96,
		pixel: true,
		trim: true,
		bleed: true,
		pack: true,
		padding: 2,
		maxSize: 2048
	};

	for (let i = 2; i < argv.length; i++) {
		const arg = argv[i];
		const next = () => {
			const value = argv[++i];
			if (value === undefined) fail(`${arg} needs a value`);
			return value;
		};
		switch (arg) {
			case '--help':
			case '-h':
				usage();
				process.exit(0);
			case '--input':
				options.input = next();
				break;
			case '--out':
				options.out = next();
				break;
			case '--grid': {
				const size = parseSize(next(), '--grid');
				options.cols = size.w;
				options.rows = size.h;
				break;
			}
			case '--frame':
				options.frame = parseSize(next(), '--frame');
				break;
			case '--animation':
				options.animation = next();
				break;
			case '--fps':
				options.fps = Number(next());
				if (!(options.fps > 0)) fail('--fps must be positive');
				break;
			case '--key':
				options.key = next();
				break;
			case '--no-key':
				options.keyEnabled = false;
				break;
			case '--tolerance':
				options.tolerance = Number(next());
				if (!(options.tolerance >= 0 && options.tolerance <= 441)) {
					fail('--tolerance must be between 0 and 441');
				}
				break;
			case '--mode': {
				const mode = next();
				if (mode !== 'flood' && mode !== 'global') fail('--mode must be flood or global');
				options.mode = mode;
				break;
			}
			case '--no-key-guard':
				options.keyGuard = false;
				break;
			case '--no-despill':
				options.despill = false;
				break;
			case '--alpha-threshold':
				options.alphaThreshold = Number(next());
				if (!(options.alphaThreshold >= 0 && options.alphaThreshold <= 255)) {
					fail('--alpha-threshold must be between 0 and 255');
				}
				break;
			case '--smooth':
				options.pixel = false;
				break;
			case '--no-trim':
				options.trim = false;
				break;
			case '--no-bleed':
				options.bleed = false;
				break;
			case '--no-pack':
				options.pack = false;
				break;
			case '--padding':
				options.padding = Number(next());
				if (!(options.padding >= 0)) fail('--padding must be >= 0');
				break;
			case '--max-size':
				options.maxSize = Number(next());
				if (!(options.maxSize > 0)) fail('--max-size must be positive');
				break;
			default:
				fail(`unknown option ${arg} (try --help)`);
		}
	}

	if (!options.input) fail('--input is required');
	if (!options.out) fail('--out is required');
	if (!existsSync(options.input)) fail(`input not found: ${options.input}`);
	return options;
}

function hexToRgb(hex) {
	const match = /^#?([0-9a-f]{6})$/i.exec(hex);
	if (!match) fail(`--key must be a 6-digit hex colour, got "${hex}"`);
	const value = Number.parseInt(match[1], 16);
	return { r: (value >> 16) & 255, g: (value >> 8) & 255, b: value & 255 };
}

function isBackground(buffer, offset, key, tolerance, guard) {
	const r = buffer[offset];
	const g = buffer[offset + 1];
	const b = buffer[offset + 2];
	const dr = r - key.r;
	const dg = g - key.g;
	const db = b - key.b;
	if (dr * dr + dg * dg + db * db > tolerance * tolerance) return false;
	// Distance alone would key grey or white at a loose tolerance; require the pixel to
	// actually lean towards the key hue so real art survives.
	if (guard && !(r - g >= 20 && b - g >= 20)) return false;
	return true;
}

/** Border flood fill: only background reachable from the sheet edge is removed. */
function keyFlood(data, width, height, key, tolerance, guard) {
	const visited = new Uint8Array(width * height);
	const stack = new Int32Array(width * height);
	let top = 0;
	const push = (x, y) => {
		const index = y * width + x;
		if (visited[index]) return;
		visited[index] = 1;
		stack[top++] = index;
	};
	for (let x = 0; x < width; x++) {
		push(x, 0);
		push(x, height - 1);
	}
	for (let y = 0; y < height; y++) {
		push(0, y);
		push(width - 1, y);
	}
	let keyed = 0;
	while (top > 0) {
		const index = stack[--top];
		const offset = index * 4;
		// Already-transparent pixels are background too: keying must travel through them,
		// otherwise a sheet with a genuine alpha channel keys only its first border ring.
		if (data[offset + 3] !== 0) {
			if (!isBackground(data, offset, key, tolerance, guard)) continue;
			data[offset] = 0;
			data[offset + 1] = 0;
			data[offset + 2] = 0;
			data[offset + 3] = 0;
			keyed++;
		}
		const x = index % width;
		const y = (index - x) / width;
		if (x > 0) push(x - 1, y);
		if (x + 1 < width) push(x + 1, y);
		if (y > 0) push(x, y - 1);
		if (y + 1 < height) push(x, y + 1);
	}
	return keyed;
}

/** Global key: every matching pixel, connected or not. Use only for clean sheets. */
function keyGlobal(data, width, height, key, tolerance, guard) {
	let keyed = 0;
	for (let index = 0; index < width * height; index++) {
		const offset = index * 4;
		if (data[offset + 3] === 0) continue;
		if (!isBackground(data, offset, key, tolerance, guard)) continue;
		data[offset] = 0;
		data[offset + 1] = 0;
		data[offset + 2] = 0;
		data[offset + 3] = 0;
		keyed++;
	}
	return keyed;
}

/** Pull magenta cast out of anti-aliased fringe pixels before alpha is hardened. */
function despill(data) {
	for (let offset = 0; offset < data.length; offset += 4) {
		const alpha = data[offset + 3];
		if (alpha === 0 || alpha === 255) continue;
		const g = data[offset + 1];
		data[offset] = Math.min(data[offset], g + 32);
		data[offset + 2] = Math.min(data[offset + 2], g + 32);
	}
}

/** Pixel-art snap: alpha becomes strictly 0 or 255. */
function hardAlpha(data, threshold) {
	let partial = 0;
	for (let offset = 3; offset < data.length; offset += 4) {
		const alpha = data[offset];
		if (alpha === 0 || alpha === 255) continue;
		partial++;
		data[offset] = alpha >= threshold ? 255 : 0;
	}
	return partial;
}

/**
 * Copy colour from opaque neighbours into transparent pixels so linear texture filtering
 * cannot pull magenta or black halos into sprite edges.
 */
function bleedEdges(data, width, height) {
	const source = Buffer.from(data);
	for (let y = 0; y < height; y++) {
		for (let x = 0; x < width; x++) {
			const offset = (y * width + x) * 4;
			if (data[offset + 3] !== 0) continue;
			let r = 0, g = 0, b = 0, count = 0;
			for (const [dx, dy] of [[-1, 0], [1, 0], [0, -1], [0, 1]]) {
				const nx = x + dx;
				const ny = y + dy;
				if (nx < 0 || ny < 0 || nx >= width || ny >= height) continue;
				const no = (ny * width + nx) * 4;
				if (source[no + 3] === 0) continue;
				r += source[no];
				g += source[no + 1];
				b += source[no + 2];
				count++;
			}
			if (!count) continue;
			data[offset] = Math.round(r / count);
			data[offset + 1] = Math.round(g / count);
			data[offset + 2] = Math.round(b / count);
		}
	}
}

/** Shared content box across every frame, so animation never jitters when trimmed. */
function contentBox(frames, width, height) {
	let minX = width, minY = height, maxX = -1, maxY = -1;
	for (const frame of frames) {
		for (let y = 0; y < height; y++) {
			for (let x = 0; x < width; x++) {
				if (frame[(y * width + x) * 4 + 3] === 0) continue;
				if (x < minX) minX = x;
				if (y < minY) minY = y;
				if (x > maxX) maxX = x;
				if (y > maxY) maxY = y;
			}
		}
	}
	if (maxX < 0) fail('every pixel was keyed out — check --key and --tolerance');
	return { x: minX, y: minY, width: maxX - minX + 1, height: maxY - minY + 1 };
}

async function main() {
	const options = parseArgs(process.argv);
	const key = hexToRgb(options.key);
	const cells = options.cols * options.rows;
	const source = sharp(await readFile(options.input)).ensureAlpha();
	const inputMeta = await source.metadata();
	const sourceWidth = inputMeta.width;
	const sourceHeight = inputMeta.height;
	const inputRatio = inputMeta.width / inputMeta.height;
	const gridRatio = (options.cols * options.frame.w) / (options.rows * options.frame.h);
	if (Math.abs(inputRatio - gridRatio) > gridRatio * 0.02) {
		console.warn(
			`build-assets: warning: input ${inputMeta.width}x${inputMeta.height} does not match ` +
				`the requested ${options.cols}x${options.rows} grid of ${options.frame.w}x${options.frame.h} cells; ` +
				'the image will be stretched to fit.'
		);
	}

	// Key at source resolution: colour distance is independent of scale, and flood fill
	// needs the real background connectivity.
	let { data, info } = await source.raw().toBuffer({ resolveWithObject: true });
	const keyed = !options.keyEnabled ? 0 :
		options.mode === 'flood'
			? keyFlood(data, info.width, info.height, key, options.tolerance, options.keyGuard)
			: keyGlobal(data, info.width, info.height, key, options.tolerance, options.keyGuard);
	if (options.keyEnabled && !keyed) fail('no background pixels matched — check --key, --tolerance and --mode');
	if (options.keyEnabled && options.despill) despill(data);

	const targetWidth = options.cols * options.frame.w;
	const targetHeight = options.rows * options.frame.h;
	const resized = sharp(data, { raw: { width: info.width, height: info.height, channels: 4 } }).resize(
		targetWidth,
		targetHeight,
		options.pixel ? { kernel: 'nearest', fit: 'fill' } : { kernel: 'mitchell', fit: 'fill' }
	);
	({ data, info } = await resized.raw().toBuffer({ resolveWithObject: true }));
	const partial = options.pixel ? hardAlpha(data, options.alphaThreshold) : 0;

	const cellFrames = [];
	for (let row = 0; row < options.rows; row++) {
		for (let col = 0; col < options.cols; col++) {
			const cell = Buffer.alloc(options.frame.w * options.frame.h * 4);
			for (let y = 0; y < options.frame.h; y++) {
				const from = ((row * options.frame.h + y) * targetWidth + col * options.frame.w) * 4;
				const to = y * options.frame.w * 4;
				data.copy(cell, to, from, from + options.frame.w * 4);
			}
			cellFrames.push(cell);
		}
	}

	const box = options.trim
		? contentBox(cellFrames, options.frame.w, options.frame.h)
		: { x: 0, y: 0, width: options.frame.w, height: options.frame.h };

	// Only clear what this script owns: an unrelated directory passed as --out must survive.
	const framesDir = path.join(options.out, 'frames');
	await mkdir(options.out, { recursive: true });
	await rm(framesDir, { recursive: true, force: true });
	await mkdir(framesDir, { recursive: true });

	const packedInput = [];
	const frames = [];
	for (let index = 0; index < cells; index++) {
		const cell = cellFrames[index];
		const crop = Buffer.alloc(box.width * box.height * 4);
		for (let y = 0; y < box.height; y++) {
			const from = ((box.y + y) * options.frame.w + box.x) * 4;
			cell.copy(crop, y * box.width * 4, from, from + box.width * 4);
		}
		if (options.bleed) bleedEdges(crop, box.width, box.height);
		const name = `frame_${index}`;
		const buffer = await sharp(crop, { raw: { width: box.width, height: box.height, channels: 4 } })
			.png({ compressionLevel: 9, palette: false })
			.toBuffer();
		await writeFile(path.join(framesDir, `${name}.png`), buffer);
		packedInput.push({ path: `${name}.png`, contents: buffer });
		frames.push({
			name,
			file: `frames/${name}.png`,
			width: box.width,
			height: box.height,
			sourceSize: { w: options.frame.w, h: options.frame.h },
			spriteSourceSize: { x: box.x, y: box.y, w: box.width, h: box.height }
		});
	}

	const manifest = {
		source: path.resolve(options.input),
		grid: { cols: options.cols, rows: options.rows, cells },
		cell: { w: options.frame.w, h: options.frame.h },
		frame: { w: box.width, h: box.height, offsetX: box.x, offsetY: box.y },
		anchor: { x: 0.5, y: 1 },
		animation: options.animation,
		fps: options.fps,
		key: options.keyEnabled ? { hex: options.key, tolerance: options.tolerance, mode: options.mode } : null,
		pixelArt: options.pixel,
		keyedPixels: keyed,
		partialAlphaBeforeSnap: partial,
		frames
	};

	let atlas = null;
	if (options.pack) {
		const packed = await packAsync(packedInput, {
			textureName: 'spritesheet',
			width: options.maxSize,
			height: options.maxSize,
			padding: options.padding,
			allowRotation: false,
			allowTrim: false,
			detectIdentical: false,
			powerOfTwo: false,
			removeFileExtension: true,
			prependFolderName: false,
			exporter: 'JsonHash',
			format: 'png'
		});
		const image = packed.find((file) => file.name.endsWith('.png'));
		const jsonFile = packed.find((file) => file.name.endsWith('.json'));
		if (!image || !jsonFile) fail('packer did not return both a PNG and a JSON');
		await writeFile(path.join(options.out, 'spritesheet.png'), image.buffer);

		// Pixi reads `pivot` as the anchor relative to a frame; bottom-centre keeps the
		// vehicle's wheel line on the tile's bottom edge regardless of trim.
		const sheet = JSON.parse(jsonFile.buffer.toString('utf8'));
		for (const frame of Object.values(sheet.frames)) {
			frame.pivot = { x: 0.5, y: 1 };
		}
		sheet.animations = { [options.animation]: frames.map((frame) => frame.name) };
		sheet.meta = {
			...sheet.meta,
			anchor: { x: 0.5, y: 1 },
			cellSize: { w: options.frame.w, h: options.frame.h },
			grid: { cols: options.cols, rows: options.rows },
			fps: options.fps,
			pixelArt: options.pixel
		};
		await writeFile(path.join(options.out, 'spritesheet.json'), `${JSON.stringify(sheet, null, 2)}\n`);
		atlas = {
			image: 'spritesheet.png',
			json: 'spritesheet.json',
			size: sheet.meta.size,
			frames: frames.length
		};
	}

	await writeFile(
		path.join(options.out, 'manifest.json'),
		`${JSON.stringify({ ...manifest, atlas }, null, 2)}\n`
	);

	console.log(
		`build-assets: ${cells} frame(s) ${box.width}x${box.height} from ${sourceWidth}x${sourceHeight}, ` +
			`${keyed} background px keyed` +
			(options.pixel ? `, ${partial} partial-alpha px snapped` : '') +
			(options.pack ? `, atlas ${atlas.size.w}x${atlas.size.h}` : ', frames only') +
			` -> ${options.out}`
	);
}

main().catch((error) => fail(error instanceof Error ? error.message : String(error)));
