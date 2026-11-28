// The Delivery manual: a generic, human-facing wiki of how the game works.
// It describes rules that hold in every city; each city's own numbers live in
// that city's configuration and in-game panels, not here.

export interface ManualPage {
	href: string;
	title: string;
	/** One line for the hub index and previous/next cards. */
	blurb: string;
}

const base = '/delivery/how-to-play';

export const manualPages: ManualPage[] = [
	{ href: base, title: 'Overview', blurb: 'What Delivery is, who decides what, and how a run unfolds.' },
	{ href: `${base}/city`, title: 'The city and its growth', blurb: 'Tiles, districts, tiers, pressure and the endless expansion.' },
	{ href: `${base}/orders`, title: 'Orders', blurb: 'How demand appears, the life of an order, deadlines, kinds and pay.' },
	{ href: `${base}/fleet`, title: 'Vehicles and energy', blurb: 'Vehicle classes, battery, paid charging, movement and automation.' },
	{ href: `${base}/money`, title: 'Money', blurb: 'Income, operating costs, the ledger, credit and bankruptcy.' },
	{ href: `${base}/customers`, title: 'Customers and reputation', blurb: 'Service quality, district pay, satisfaction, churn and rush hours.' },
	{ href: `${base}/events`, title: 'Disruptions and contracts', blurb: 'Announced storms, outages and strikes, and the monthly bets.' },
	{ href: `${base}/scoring`, title: 'Scoring and run modes', blurb: 'The score formula, standard and relaxed runs, retiring and replays.' },
	{ href: `${base}/ai`, title: 'Playing through an AI', blurb: 'What your AI sees, what it can do, and the levers you can brief.' },
	{ href: `${base}/strategies`, title: 'Strategies and trade-offs', blurb: 'The real decisions of each phase and playstyles to try.' },
	{ href: `${base}/glossary`, title: 'Glossary', blurb: 'Every term the game and its AI use, in one place.' }
];
