import { gameTitle } from '@drbrain/ui/title';

/** Site brand: the Dr Brain collection of reimplemented games. */
export const SITE = 'Dr Brain';
/** This game within the collection. */
export const GAME = 'Motor Programming';
/** Full product name used in titles, prompts and docs. */
export const TITLE = `${SITE} - ${GAME}`;

/** Document title for a page: "<page> · Motor Programming · drbrain". */
export function pageTitle(page?: string): string {
	return gameTitle('motor', page);
}
