import { games } from './catalog';

/**
 * Document title for a game page: "<page> · <Game> · drbrain", or "<Game> · drbrain"
 * for the game's landing page. One format for every game.
 */
export function gameTitle(gameId: string, page?: string): string {
	const game = games.find((g) => g.id === gameId)?.name ?? gameId;
	return page ? `${page} · ${game} · drbrain` : `${game} · drbrain`;
}
