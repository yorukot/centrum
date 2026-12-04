/** Anything the API or callers may hand us as a timestamp. */
export type DateInput = string | number | Date | null | undefined;

export function toDate(value: DateInput): Date | null {
	if (value === null || value === undefined || value === '') return null;
	const d = value instanceof Date ? value : new Date(value);
	return Number.isNaN(d.getTime()) ? null : d;
}

const SECOND = 1000;
const MINUTE = 60 * SECOND;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;
const WEEK = 7 * DAY;

export type RelativeStyle = 'short' | 'long';

/**
 * Compact relative time, Linear style: "just now", "3m ago", "2h ago", "5d ago",
 * then an absolute date ("Mar 4" / "Mar 4, 2025"). Future dates read "in 3m".
 */
export function formatRelative(
	value: DateInput,
	now: number = Date.now(),
	style: RelativeStyle = 'short'
): string {
	const date = toDate(value);
	if (!date) return '';
	const diff = now - date.getTime();
	const abs = Math.abs(diff);
	const future = diff < 0;

	// Timestamps slightly ahead of the shared clock (15 s tick, server clock skew)
	// are "just now", not "in a moment".
	if (abs < 45 * SECOND || (future && abs < 2 * MINUTE)) return 'just now';

	let n: number;
	let unit: 'm' | 'h' | 'd' | 'w';
	if (abs < HOUR) {
		n = Math.max(1, Math.round(abs / MINUTE));
		unit = 'm';
	} else if (abs < DAY) {
		n = Math.round(abs / HOUR);
		unit = 'h';
	} else if (abs < WEEK) {
		n = Math.round(abs / DAY);
		unit = 'd';
	} else if (abs < 5 * WEEK) {
		n = Math.round(abs / WEEK);
		unit = 'w';
	} else {
		return formatDate(date, now);
	}

	const words = { m: 'minute', h: 'hour', d: 'day', w: 'week' } as const;
	const amount = style === 'short' ? `${n}${unit}` : `${n} ${words[unit]}${n === 1 ? '' : 's'}`;
	return future ? `in ${amount}` : `${amount} ago`;
}

/** "Mar 4" for the current year, otherwise "Mar 4, 2025". */
export function formatDate(value: DateInput, now: number = Date.now()): string {
	const date = toDate(value);
	if (!date) return '';
	const sameYear = date.getFullYear() === new Date(now).getFullYear();
	return date.toLocaleDateString(undefined, {
		month: 'short',
		day: 'numeric',
		...(sameYear ? {} : { year: 'numeric' })
	});
}

/** "14:03" (locale-aware) for message timestamps. */
export function formatTime(value: DateInput): string {
	const date = toDate(value);
	if (!date) return '';
	return date.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' });
}

/** Full absolute timestamp for tooltips: "Wed, Dec 4, 2026, 14:03:12 GMT+1". */
export function formatAbsolute(value: DateInput): string {
	const date = toDate(value);
	if (!date) return '';
	return date.toLocaleString(undefined, {
		weekday: 'short',
		year: 'numeric',
		month: 'short',
		day: 'numeric',
		hour: '2-digit',
		minute: '2-digit',
		second: '2-digit',
		timeZoneName: 'short'
	});
}

/** Human duration between two instants: "45s", "12m", "3h 20m", "2d 4h". */
export function formatDuration(from: DateInput, to: DateInput = Date.now()): string {
	const a = toDate(from);
	const b = toDate(to);
	if (!a || !b) return '';
	const ms = Math.max(0, b.getTime() - a.getTime());
	if (ms < MINUTE) return `${Math.floor(ms / SECOND)}s`;
	if (ms < HOUR) return `${Math.floor(ms / MINUTE)}m`;
	if (ms < DAY) {
		const h = Math.floor(ms / HOUR);
		const m = Math.floor((ms % HOUR) / MINUTE);
		return m ? `${h}h ${m}m` : `${h}h`;
	}
	const d = Math.floor(ms / DAY);
	const h = Math.floor((ms % DAY) / HOUR);
	return h ? `${d}d ${h}h` : `${d}d`;
}
