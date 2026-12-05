// The Motor Programming manual is a single page with anchored sections; this
// list drives the sidebar and keeps the in-page links in one place.

export interface ManualSection {
	/** Section element id, linked as `#<id>`. */
	id: string;
	label: string;
}

export const manualSections: ManualSection[] = [
	{ id: 'game', label: 'The game' },
	{ id: 'example', label: 'A worked example' },
	{ id: 'instructions', label: 'Instructions' },
	{ id: 'tiles', label: 'Board tiles' },
	{ id: 'rules', label: 'Rules' },
	{ id: 'controls', label: 'Controls' },
	{ id: 'tips', label: 'Tips' },
	{ id: 'ai', label: 'Playing with an AI' }
];
