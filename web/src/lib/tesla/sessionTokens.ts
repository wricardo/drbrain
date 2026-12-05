// Browser-side memory of the Tesla sessions this browser created, and the secret
// owner tokens that prove it. Only the creator may drive a session; watching is
// public. Every function tolerates unavailable storage and corrupt JSON.

const LAST_SESSION_KEY = 'drbrain-tesla.lastSession';
const OWN_SESSIONS_KEY = 'drbrain-tesla.ownSessions';
const OWNER_TOKENS_KEY = 'drbrain-tesla.ownerTokens';

/** How many session ids this browser remembers as its own (newest kept). */
export const MAX_OWN_SESSIONS = 200;

/** Remembers the session this browser created and, when given, its owner token. */
export function rememberSession(id: string, ownerToken?: string | null): void {
	if (ownerToken) rememberOwnerToken(id, ownerToken);
	try {
		localStorage.setItem(LAST_SESSION_KEY, id);
	} catch {
		// storage unavailable: the Continue card just won't show
	}
	try {
		const ids = ownSessionIds().filter((x) => x !== id);
		ids.push(id);
		localStorage.setItem(OWN_SESSIONS_KEY, JSON.stringify(ids.slice(-MAX_OWN_SESSIONS)));
	} catch {
		// storage unavailable: own sessions just won't be recognised
	}
}

/**
 * Remembers the secret owner token createSession returned. The session id is
 * public (spectator links); the token is the only proof this browser may drive.
 * Only the newest MAX_OWN_SESSIONS are kept.
 */
export function rememberOwnerToken(id: string, token: string): void {
	try {
		const all = ownerTokens();
		delete all[id];
		all[id] = token; // object keys keep insertion order: newest last
		const keep = Object.entries(all).slice(-MAX_OWN_SESSIONS);
		localStorage.setItem(OWNER_TOKENS_KEY, JSON.stringify(Object.fromEntries(keep)));
	} catch {
		// storage unavailable: the run just cannot be driven from this browser
	}
}

/** Owner tokens remembered by this browser, by session id; {} when none, corrupt, or unavailable. */
export function ownerTokens(): Record<string, string> {
	try {
		const raw = localStorage.getItem(OWNER_TOKENS_KEY);
		const parsed: unknown = raw ? JSON.parse(raw) : {};
		if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return {};
		const out: Record<string, string> = {};
		for (const [k, v] of Object.entries(parsed)) if (typeof v === 'string' && v) out[k] = v;
		return out;
	} catch {
		return {};
	}
}

/** The owner token for one session, or null for a session this browser did not create. */
export function ownerTokenFor(id: string): string | null {
	return ownerTokens()[id] ?? null;
}

/** Whether this browser started the session. A signed-in owner on another browser also may drive. */
export function ownsSession(id: string): boolean {
	return ownerTokenFor(id) !== null;
}

/** Forgets the tokens of the given sessions (after they were deleted, or refused). */
export function forgetOwnerTokens(ids: string[]): void {
	try {
		const all = ownerTokens();
		for (const id of ids) delete all[id];
		localStorage.setItem(OWNER_TOKENS_KEY, JSON.stringify(all));
	} catch {
		// ignore
	}
}

/** Ids of the sessions created in this browser (oldest first); [] when none or storage is unavailable. */
export function ownSessionIds(): string[] {
	try {
		const raw = localStorage.getItem(OWN_SESSIONS_KEY);
		const parsed: unknown = raw ? JSON.parse(raw) : [];
		return Array.isArray(parsed) ? parsed.filter((x): x is string => typeof x === 'string') : [];
	} catch {
		return [];
	}
}

/** The session id saved by rememberSession, or null. */
export function lastSessionId(): string | null {
	try {
		return localStorage.getItem(LAST_SESSION_KEY);
	} catch {
		return null;
	}
}
