/** Trailing-edge debounce. `cancel()` drops a pending call. */
export function debounce<A extends unknown[]>(
	fn: (...args: A) => void,
	wait: number
): ((...args: A) => void) & { cancel: () => void } {
	let timer: ReturnType<typeof setTimeout> | undefined;
	const debounced = (...args: A) => {
		clearTimeout(timer);
		timer = setTimeout(() => fn(...args), wait);
	};
	debounced.cancel = () => clearTimeout(timer);
	return debounced;
}
