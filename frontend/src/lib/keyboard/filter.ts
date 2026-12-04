/**
 * `/`: focus the page's own filter field (any visible element marked `data-filter-input`).
 * Returns false when the page has none, so the shortcut declines and the key passes through.
 */
export function focusFilter(): boolean {
	const target = [...document.querySelectorAll<HTMLElement>('[data-filter-input]')].find(
		(el) => el.offsetParent !== null
	);
	if (!target) return false;
	target.focus();
	if (target instanceof HTMLInputElement) target.select();
	return true;
}
