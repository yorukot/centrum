/** True when keyboard input should go to the element, not to global shortcuts. */
export function isEditableTarget(target: EventTarget | null): boolean {
	if (!(target instanceof HTMLElement)) return false;
	if (target.isContentEditable) return true;
	const tag = target.tagName;
	if (tag === 'TEXTAREA' || tag === 'SELECT') return true;
	if (tag === 'INPUT') {
		const type = (target as HTMLInputElement).type;
		return !['checkbox', 'radio', 'button', 'submit', 'reset', 'range', 'color', 'file'].includes(
			type
		);
	}
	return target.closest('[contenteditable="true"]') !== null;
}

const AUTOFOCUS_SELECTOR = [
	'[autofocus]',
	'[data-autofocus]',
	'input:not([type="hidden"]):not([disabled])',
	'textarea:not([disabled])',
	'[contenteditable="true"]'
].join(',');

/**
 * `onOpenAutoFocus` default for dialogs and sheets: focus the first form field
 * (or an element marked `data-autofocus`); otherwise focus the content itself so
 * no header button shows a focus ring or opens its tooltip.
 */
export function focusFirstField(event: Event, content: HTMLElement | null | undefined): void {
	if (!content) return; // keep the library default
	event.preventDefault();
	const target = content.querySelector<HTMLElement>(AUTOFOCUS_SELECTOR);
	(target ?? content).focus({ preventScroll: true });
}
