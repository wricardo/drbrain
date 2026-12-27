/** Instanceable scene API shared by game 3D boards. `V` is the game's render state. */
export type SceneHandle<V> = {
	/** Draw this render state. Called whenever the page's derived view changes. */
	update(view: V): void;
	setOverview(on: boolean): void;
	dispose(): void;
};

export type SceneEvents = {
	/** Whether the board is too large to show whole at a readable tile size. */
	followable(on: boolean): void;
	contextLost(): void;
	/** The token has finished every queued move. */
	settled?(): void;
};
