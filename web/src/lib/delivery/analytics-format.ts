const moneyFormat = new Intl.NumberFormat('en-US', {
	style: 'currency',
	currency: 'USD',
	maximumFractionDigits: 0
});

const countFormat = new Intl.NumberFormat('en-US', {
	maximumFractionDigits: 0
});

export function formatMoney(value: number): string {
	return moneyFormat.format(value);
}

export function formatCount(value: number): string {
	return countFormat.format(Math.round(value));
}

export function formatReputation(value: number): string {
	return value.toFixed(2);
}

/**
 * Format elapsed seconds as a compact duration ("45s", "3m 05s", "2h 07m").
 * Used wherever a session's run time is shown; the value is wall clock, so
 * pauses are already included by the server.
 */
export function formatDuration(seconds: number): string {
	const total = Math.max(0, Math.round(seconds));
	const hours = Math.floor(total / 3600);
	const minutes = Math.floor((total % 3600) / 60);
	const secs = total % 60;
	if (hours > 0) return `${hours}h ${String(minutes).padStart(2, '0')}m`;
	if (minutes > 0) return `${minutes}m ${String(secs).padStart(2, '0')}s`;
	return `${secs}s`;
}
