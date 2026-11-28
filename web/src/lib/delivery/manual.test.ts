import { existsSync, readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { expect, it } from 'vitest';
import { manualPages } from './manual';
import { unlockHelp } from './tiers';

// Manual pages live under src/routes/delivery/how-to-play/<slug>/+page.svelte.
function routeFile(path: string): string {
	return resolve(process.cwd(), `src/routes${path}/+page.svelte`);
}

it('backs every manual page with a route', () => {
	for (const page of manualPages) expect(existsSync(routeFile(page.href)), page.href).toBe(true);
});

it('links every tier unlock to an anchor that exists in the manual', () => {
	const unlocks = new Set<string>();
	for (const map of ['city', 'sandbox', 'saopaulo', 'saopaulo2']) {
		const doc = JSON.parse(readFileSync(resolve(process.cwd(), `../games/delivery/maps/${map}.json`), 'utf8'));
		for (const tier of doc.tiers ?? []) for (const mechanic of tier.unlocks ?? []) unlocks.add(mechanic);
	}
	expect(unlocks.size).toBeGreaterThan(0);
	for (const mechanic of [...unlocks, 'not_a_mechanic']) {
		const [path, anchor] = unlockHelp(mechanic).href.split('#');
		const file = routeFile(path);
		expect(existsSync(file), `${mechanic} -> ${path}`).toBe(true);
		expect(readFileSync(file, 'utf8'), `${mechanic} -> #${anchor}`).toContain(`id="${anchor}"`);
	}
});
