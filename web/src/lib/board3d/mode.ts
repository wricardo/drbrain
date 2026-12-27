export type BoardMode = '3d' | '2d';

/** 3D is the default; anything other than a saved '2d' means 3D. */
export function readBoardMode(key: string): BoardMode {
	try {
		return localStorage.getItem(key) === '2d' ? '2d' : '3d';
	} catch {
		return '3d';
	}
}

export function saveBoardMode(key: string, mode: BoardMode): void {
	try {
		localStorage.setItem(key, mode);
	} catch {
		// storage unavailable: the choice lasts for this visit
	}
}
