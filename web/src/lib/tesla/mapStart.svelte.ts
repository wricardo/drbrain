import type { Client } from '@urql/svelte';
import { goto } from '$app/navigation';
import { createGameSession } from '$lib/tesla/createSession';

/** Starts a session on a map with the default settings (fog on, default move delay). */
export class MapSessionStarter {
	#client: Client;
	#onStarted: (sessionID: string) => void;

	startingId = $state('');
	error = $state('');

	get starting() {
		return this.startingId !== '';
	}

	constructor(client: Client, onStarted: (sessionID: string) => void = (id) => void goto(`/tesla/watch/${id}`)) {
		this.#client = client;
		this.#onStarted = onStarted;
	}

	/** Creates the session and hands its id to onStarted; records the error on failure. */
	async start(mapID: string, sessionName?: string) {
		if (this.starting) return;
		this.startingId = mapID;
		this.error = '';
		try {
			this.#onStarted(await createGameSession(this.#client, { mapID, name: sessionName }));
		} catch (err) {
			this.error = err instanceof Error ? err.message : 'Could not create the session';
		} finally {
			this.startingId = '';
		}
	}
}
