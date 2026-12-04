/** Copy text to the clipboard, falling back to execCommand on insecure origins. */
export async function copyText(text: string): Promise<boolean> {
	try {
		if (navigator.clipboard && window.isSecureContext) {
			await navigator.clipboard.writeText(text);
			return true;
		}
	} catch {
		// fall through
	}
	// Inside a modal dialog its focus trap pulls focus back from a textarea on <body>, and
	// execCommand then "succeeds" while copying nothing: put the textarea in the dialog.
	const previous = document.activeElement instanceof HTMLElement ? document.activeElement : null;
	const host = previous?.closest('[role="dialog"], [role="alertdialog"]') ?? document.body;
	const area = document.createElement('textarea');
	area.value = text;
	area.setAttribute('readonly', '');
	area.style.position = 'fixed';
	area.style.top = '0';
	area.style.left = '0';
	area.style.opacity = '0';
	host.appendChild(area);
	area.focus({ preventScroll: true });
	area.select();
	let ok: boolean;
	try {
		ok = document.activeElement === area && document.execCommand('copy');
	} catch {
		ok = false;
	}
	area.remove();
	previous?.focus({ preventScroll: true });
	return ok;
}
