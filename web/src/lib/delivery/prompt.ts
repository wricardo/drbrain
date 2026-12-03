import { manualPages } from './manual';

/** The slice of a delivery snapshot the prompt needs. Kept structural so a full Snapshot passes. */
export interface PromptSession {
	id: string;
}

export interface PromptOptions {
	/**
	 * The secret returned by createSession for this browser. Null when this
	 * browser is watching someone else's city; the prompt must not invent one.
	 */
	ownerToken?: string | null;
	/** False means the page is read-only. Defaults to true. */
	canPlay?: boolean;
}

/**
 * Builds the prompt a player copies into an AI chat to play one existing
 * Delivery session through GraphQL. It carries only what is needed to reach
 * and authenticate against the session (id, endpoint, token), a short manual,
 * and the operation list; it deliberately omits the current game state so the
 * agent reads that from the API itself.
 *
 * The owner token is a credential. A read-only/spectator prompt never includes
 * one, and the account-owned case tells the agent to ask for a bearer token
 * instead of printing the account credential into the page.
 */
export function buildSessionPrompt(origin: string, s: PromptSession, opts: PromptOptions = {}): string {
	const ownerToken = opts.ownerToken?.trim() || null;
	const canPlay = opts.canPlay ?? true;
	const tokenArg = ownerToken ? `, ownerToken: "${ownerToken}"` : '';
	const ownership = ownerToken
		? `Owner token (secret; keep it private and send it on every mutation below): ${ownerToken}`
		: canPlay
			? `This city is playable from my browser, but this page holds no owner token. If it belongs to my drbrain account, mutations need that account's bearer token in the Authorization header; a session created before owner tokens may need no credential. I will provide the token when needed. Do not ask for an owner token.`
			: `Read-only view: this browser does not hold this city's owner token or owning-account credential. You can read the session, but mutations will be FORBIDDEN. Ask me for the credential before trying to change it.`;
	const authNote = ownerToken
		? `The ownerToken above is the credential. Every mutation below accepts it as ownerToken; without it the server answers FORBIDDEN.`
		: canPlay
			? `If this city belongs to my account, send the account bearer token as the request header \`Authorization: Bearer <token>\` on every request. If it is a legacy open session, mutations need no credential.`
			: `This is a read-only session for this browser; do not attempt mutations.`;

	return `Use the DrBrain Delivery GraphQL API to run existing session ${s.id} as the company's management. I own this city and set its goals and style; follow my brief, and when I don't give one, aim for the highest score.

Session ID: ${s.id}
${ownership}
GraphQL endpoint: ${origin}/graphql
GraphQL Playground: ${origin}/graphql/playground
Full rules and every field: ${origin}/delivery/llms.txt
Game manual (the human rules I read): ${origin}/delivery/how-to-play
Watch this city live: ${origin}/delivery?city=${encodeURIComponent(s.id)}

${authNote}

## Explore the schema first
Introspection is enabled and the SDL descriptions are the source of truth. At the Playground or endpoint run \`{ __schema { types { name } } }\` / \`{ __type(name: "Mutation") { fields { name args { name } } } }\` whenever a field, argument, enum or return shape is unclear. Queries are namespaced under \`delivery\`, so they look like \`query { delivery { ... } }\`. Mutations are flat root fields named \`delivery\` + the capitalized operation (\`moveCar\` is \`deliveryMoveCar\`), so they look like \`mutation { deliveryMoveCar(...) { id queuedMoves } }\`.

Main queries:
- \`session(id: ID!): Delivery_Snapshot!\` — full current state: tick, speed, city view, cars, orders/openOrders, ledger, carClasses, tier, tiers, events, forecast, activeDisruptions, contractOffers, activeContracts, contractHistory and builds.
- \`assignQuotes(id: ID!, orderId: ID!, carIds: [ID!])\` — price one order on the named cars, or the whole fleet when \`carIds\` is omitted, in one call; every row echoes \`orderId\` and \`carId\`.
- \`carQuotes(id: ID!, carId: ID!, limit: Int = 50)\` — price the open orders one car could take, newest first; work held by another car is omitted, and a refusal stays as \`valid: false\` with the reason.
- \`routeQuote(id: ID!, carId: ID!, x: Int!, y: Int!)\` — the engine's own class-aware route to a tile: \`tiles\`, \`energy\`, \`energyCost\`, \`batteryAfter\`; no directions, so the route-planner licence still owns planning.
- \`sessionConfig(id: ID!): String!\` — the city document frozen with this run, with the same keys as \`cityConfig\`; read prices and thresholds here rather than from a catalogue city that may have been edited.
- \`carView(id: ID!, carId: ID!, radius: Int = 2): Delivery_CarWindow!\` — cheap local window around one car; radius is clamped to 10.
- \`events(id: ID!, sinceTick: Int = 0, limit: Int = 200): Delivery_EventFeed!\` — deltas by tick, with \`oldestTick\`/\`truncated\` for gaps.
- \`buildQuote(id, kind: ROAD|BRIDGE|DEPOT|CHARGING_HUB|CHARGER, x, y) { price valid reason }\` — authoritative current infrastructure price and placement decision; never infer prices from terrain or config.
- \`canPlaySession(id: ID!, ownerToken: String): Boolean!\` — whether this caller may mutate; never errors, false for unknown sessions.
- \`cities\`, \`city(id)\`, \`sessions(...)\` — optional discovery of cities and saves.

Subscription root \`deliverySession(id: ID!): Delivery_Snapshot!\` streams snapshots when the client supports graphql-ws. Order frames by \`seq\`, not \`tick\`: tick stalls while the clock is paused, yet a queued move, purchase or rename still bumps the state, so several distinct frames share one tick. Keep the highest \`seq\` you have rendered and drop any frame with \`seq <= lastSeen\` (it is monotonic and persisted, so it also rejects a stale frame after a reconnect).

Main mutations (root fields, written below without the \`delivery\` prefix: \`assignOrder\` is \`deliveryAssignOrder\`, etc.; all creator-only, all return the updated \`Delivery_Snapshot\` unless noted; \`moveCar\` and \`clearMoves\` return only the \`Delivery_CarView\`). \`moveCar\` takes a list, so a whole route for one car is one call. Aliased root mutations run in order, which is how several \`cars\` are driven in one document, e.g. \`mutation { m0: deliveryMoveCar(id, carId: "car_1", directions: [NORTH]) { id } m1: deliveryMoveCar(id, carId: "car_2", directions: [EAST]) { id } }\`:
- \`assignOrder(id, orderId, carId, ownerToken)\` — point an order at a car and refresh its deadline from that car's position. With the autopilot licence owned this also turns auto-run on for a car that is not already driving, so the car collects and delivers without a separate \`setAutoRun\`; a car already auto-running is not interrupted. Without the licence the car stays manual. Compare candidates first with \`assignQuotes\`/\`carQuotes\`.
- \`assignOrders(id, assignments: [{orderId, carId}], ownerToken)\` — commit several assignments atomically: either every row applies or none does, and the world is restored on a refusal. Empty list is INVALID_ARGUMENT.
- \`reassignOrder(id, orderId, toCarId, ownerToken)\` — move an ASSIGNED order to another car in one step, keeping its deadline; a refusal leaves the original assignment untouched. Batch members move together; picked-up cargo cannot be reassigned.
- \`unassignOrder(id, orderId, ownerToken)\` — return the order to PENDING.
- \`declineOrder(id, orderId, ownerToken)\` — refuse a PENDING or ASSIGNED order before pickup. No cash fine, but it counts as a service outcome, so decline rather than let work expire. Needs the \`decline\` mechanic unlocked (tier 2 on the shipped maps).
- \`moveCar(id, carId, directions: [NORTH|SOUTH|EAST|WEST], ownerToken)\` — append the route to the car's queue; does not advance the clock. Pass the whole path in one call instead of one mutation per tile. Returns that car (\`queuedMoves\` shows the plan; position and \`lastReject\` are unchanged until a tick). The 64-step cap is all-or-nothing.
- \`clearMoves(id, carId, ownerToken)\` — drop the whole queued route.
- \`setSpeed(id, speed: Int, ownerToken)\` — clock multiplier; 0 pauses, 1/2/4 run.
- \`waitUntil(id, tick, ticks, ownerToken)\` — block until the running clock reaches an absolute future \`tick\` or \`ticks\` from now; pass exactly one. One call may wait at most a minute of wall clock at the current speed (about 100 ticks at 1x on a 600 ms tick, 400 at 4x), so a longer stretch is several calls; exceeding it is INVALID_ARGUMENT. Also fails INVALID_ARGUMENT if the session is paused, including when paused mid-wait; resume it with \`setSpeed\` first. The snapshot's \`events\` covers only the window you waited through; use the \`events\` query for history.
- \`towCar(id, carId, ownerToken)\` — return a stranded car to its nearest depot for a fee. Orders assigned but not yet picked up go back to the pending pool; cargo already aboard stays with the car. The car then rests for a cooldown (\`towCooldownTicks\`) that grows each time that car is towed; it may still charge while resting but cannot move, and its queue is kept.
- \`buyCar(id, className, depotId = "d_main", ownerToken)\` — buy a vehicle at a depot.
- \`buyLicense(id, license: ROUTE_PLANNER|AUTOPILOT, ownerToken)\` — buy an automation licence once the \`route_planner\` mechanic is unlocked. \`licenseOffers\` prices both before you buy (\`price\`, \`perDay\`, \`owned\`, \`requires\`). ROUTE_PLANNER enables \`driveTo\`; AUTOPILOT requires it and enables auto-run.
- \`driveTo(id, carId, x, y, ownerToken)\` — one planned destination; cancels auto-run on that car.
- \`setAutoRun(id, carId, enabled, ownerToken)\`, \`cancelDrive(id, carId, ownerToken)\` — drive assigned work automatically / stop driving and keep assignments.
- \`build(id, kind: ROAD|BRIDGE|DEPOT|CHARGING_HUB|CHARGER, x, y, ownerToken)\` — build at the previewed tile; revalidates placement, unlocks, limits and affordability.
- \`acceptContract(id, offerID, ownerToken)\` — commit to a monthly offer before \`offerUntilTick\`. Read \`contractOffers\`, \`activeContracts\`, and \`contractHistory\` for terms and progress.
- \`transferOrder(id, orderId, toCarId, ownerToken)\` — transfer picked-up cargo between cars at the same depot. Reserved capacity and cold-chain rules still apply; delivery and spoil deadlines never reset.
- \`winBackCustomer(id, customerId, ownerToken)\` — pay \`satisfaction.win_back_price\` to end a churned customer's cooldown immediately. Needs the \`satisfaction\` mechanic unlocked.
- \`sellCar(id, carId, ownerToken)\` — sell a vehicle for the exact current \`cars[].resaleValue\` quote, including mileage depreciation when enabled; refused for the last vehicle or while it carries cargo or has an order assigned.
- \`retire(id, ownerToken)\` — end the run for good; later mutations fail with GAME_OVER.
- \`saveSession(id, ownerToken)\`, \`renameSession(id, displayName, ownerToken)\` — save now / name the save.
- \`evictSession(id, ownerToken)\`, \`deleteSession(id, ownerToken)\` — save-then-unload / delete permanently; both return Boolean, not a snapshot.
- \`createSession(id, seed, cityId, mode, displayName)\` — start a new game (\`seed\` is any label, e.g. \`"7"\` or \`"euaeuaeu"\`, returned verbatim as \`session.seed\` so create → read seed → replay round-trips; \`mode\`: STANDARD default, or RELAXED; \`displayName\` names the save up front, no rename needed); returns the secret \`ownerToken\`. \`claimSessions(claims)\` attaches guest saves to the signed-in account.

Read the state before acting, for example:
query {
  delivery {
    session(id: "${s.id}") {
      tick paused speed
      city { id name width height rows hiddenTiles kitchens { id name x y queueLength slots } customers { id name x y } depots { id name x y } chargers { id name x y } charging { depotRate chargerRate chargerPricePerTick depotPricePerTick } }
      cars { id name className x y battery maxBattery capacity load freeBoxes purchasePrice resaleValue state queuedMove queuedMoves lastReject tows towCooldownTicks }
      openOrders { id itemName quantity kind kitchen { id name x y } customer { id name x y } state assignedCar readyTick spoilTick batchId ticksLeft reward }
      batches { id members delivered onTime bonus }
      economy { dailyCostEstimate monthlyCostEstimate runwayMonths nextBillingTick carCosts { carId wagePerDay maintenancePerDay odometer saleValue } }
      ledger { money reputation deliveries lateDeliveries expiredOrders ordersSpoiled onTimeStreak tows operationsPaid }
      tier
      licenseOffers { license price perDay owned requires }
      tiers { id index title description applied eligible unmet unlocks }
      forecast { id kind startTick endTick district kitchenID kitchen { name } tiles { x y } }
      activeDisruptions { id kind startTick endTick district kitchenID kitchen { name } tiles { x y } }
      contractOffers { id kind offerUntilTick startTick endTick district kitchenID kitchen { name } target minOnTimeRate bonus penalty penaltyEach }
      activeContracts { id kind startTick endTick delivered onTime outcomes failures }
    }
  }
}

## Game manual
I learn the game from the manual below. When I name a mechanic, trade-off or playstyle, its page says what I mean; read it before acting on my brief:
${manualPages.map((page) => `- ${page.title}: ${origin}${page.href}`).join('\n')}

Delivery is a fleet-management game. You decide which order goes to which vehicle; a vehicle collects at the order's kitchen and delivers to its customer automatically on arrival, and each delivery must beat its deadline. When kitchen preparation is enabled, pickup cannot happen before \`readyTick\`: arrive with the order assigned, leave no queued departure, and wait at the kitchen for automatic pickup when ready. Read kitchen \`queueLength\` and \`slots\` to plan around congestion. Expired orders cost a fine and reputation. There is no win condition: demand always outruns the fleet and the city keeps escalating, so keep the business profitable and solvent and retire before it collapses.

Specialized orders appear only when the city configures and unlocks them. EXPRESS pays a premium but loses it when late; VIP expiry hurts satisfaction more. COLD needs an empty vehicle, forbids other cargo and new assignments while carried, and must arrive by \`spoilTick\` inclusive (it becomes terminal SPOILED on the following tick and incurs a fine). SCHEDULED can be assigned early but cannot be picked up before \`readyTick\`, even without kitchen preparation. BATCH members share \`batchId\`: assigning one assigns all remaining members to one car, requiring summed capacity; unassigning or declining one affects all unpicked members. Deliver every member on time to earn \`batches[].bonus\`.

Coordinates and movement: coordinates are (x,y) with row 0 at the TOP and y growing DOWNWARD. NORTH = y-1, SOUTH = y+1, EAST = x+1, WEST = x-1. \`moveCar\` queues steps; the running clock applies one queued step per car per tick, in order. Pass a whole route as a list of directions, e.g. \`directions: [EAST, EAST, NORTH]\`. Up to 64 steps can be queued per car (\`LIMIT_REACHED\` beyond that, and an overflowing route queues nothing). A rejected step is spent, not retried, and sets \`lastReject\` on the next tick; use \`clearMoves\` to replan when traffic or closures invalidate a route. The exception is TOWED: the car is resting after a recall, the queued step is kept, and it resumes when \`towCooldownTicks\` reaches zero.

Map glyphs: '.' road, ',' ground (costs one extra battery), '#' water (blocked), 'B' building (blocked), 'D' depot (cheapest, fastest charging, unlimited parking, configured parked wage share), 'C' charger (paid charging), 'K' kitchen, 'H' customer waiting, 'h' customer house with no live order, '?' unexplored (blocked), 'X' closed for street works (blocked), digits are cars. Moving into water, a building, an unexplored tile, a closed tile, or off the map is rejected and costs nothing. A car may always leave a closed tile it already occupies. Roads hold one car; depots, kitchens and customer addresses hold any number. Chargers hold their configured capacity.
When vehicle access is configured and unlocked, 'L' is a bike lane requiring a class with lane access. RESTRICTED means this vehicle cannot enter the target lane, terrain or a peak-banned district. Choose another route or class. Some configured classes ignore street closures; do not assume every vehicle can do so.

Orders and capacity: an order's quantity is boxes, and \`assignOrder\` admits it only when it fits beside the boxes the car already carries plus the boxes promised to its other assigned-but-unpicked orders; a car may hold several orders at once while their total fits. \`freeBoxes\` is only the currently empty hold, so subtract outstanding assignments before batching. The rejection names the carried, assigned and capacity figures. \`ticksLeft\` is signed: negative means the deadline passed but the tick has not swept the order yet. Assigning refreshes the deadline. Buy a bigger car at a depot with \`buyCar\` when the work outgrows the fleet.

Battery: every step spends the car's \`stepCost\` (bigger vehicles burn more per tile), plus the city's ground surcharge on ','. Every charge is paid by the energy delivered: \`depotPricePerTick\` per full tick at a depot, \`chargerPricePerTick\` at a standalone charger, so every tile driven is bought back. Price candidates with \`assignQuotes\` (one order, whole fleet by default) or \`carQuotes\` (one car, open orders) before assigning; a single pair is \`assignQuote\`. A car with no battery and no route to a charger is STRANDED: it cannot be assigned work (\`assignQuote\` returns valid=false), so \`towCar\` it to the nearest depot for a fee first.

Operating costs: nullable \`economy\` is available only when configured and unlocked. Daily wages use each class's rate, with the configured parked share for cars at a depot at billing. Maintenance is charged only for days a car moved and grows with its odometer; parking later does not erase it. Monthly rent covers depots beyond the first and player-built chargers. These charges scale with pressure and can take cash negative. The daily/monthly estimates assume away-from-depot cars keep working; runway is non-negative cash divided by estimated monthly costs, excluding future income and purchases. A zero monthly estimate means no cost-based runway estimate, not infinite money. Read \`nextBillingTick\` and the calendar/config for billing boundaries, and \`cars[].resaleValue\` for the actual aging-adjusted sale quote.

Tiers and closures: tiers open districts, kitchens, customers, chargers and depot bays; hidden tiles become passable only when a tier reveals them. A tier opens by itself, for free, the first tick its requirements are met, so \`eligible\` means \"applying next tick\". Street works ('X' and \`closures\`) are temporary and block entry.

## Operating loop
1. Sessions start paused, so reading and planning are safe. Resume the clock with \`deliverySetSpeed(id: "${s.id}", speed: 4${tokenArg})\`; pause it again with speed 0 when you need to replan without time passing.
2. Read the session (or \`carView\` for a large city) and note the city rows, cars and open orders.
3. Assign a live order to a car that can carry it with \`deliveryAssignOrder\`.
4. Queue the route with \`deliveryMoveCar\` (one call per car, one step per tick, up to 64 per car), then block for the next tick with \`deliveryWaitUntil(id: "${s.id}", ticks: 1${tokenArg})\` and inspect the returned snapshot (\`deliveryMoveCar\` returns just the car, not the world).
5. If \`lastReject\` is BLOCKED, CLOSED, RESTRICTED, OCCUPIED, NO_BATTERY or OFF_GRID, replan; the rejected move spent no battery. TOWED means the car is resting after a recall: wait out \`towCooldownTicks\` instead of replanning. Repeat until the order is DONE, EXPIRED, DECLINED or SPOILED, then take the next one.
6. Use \`carView(id, carId, radius)\` for cheap polling and \`events(id, sinceTick)\` for deltas.

Report what you delivered, the final tick, money, reputation, any expired or spoiled orders, and the reasoning behind your bigger decisions in the manual's terms. Do not delete the save or guess other sessions' ids.`;
}
