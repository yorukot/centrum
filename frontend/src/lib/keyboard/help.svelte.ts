/** Open state of the `?` keyboard-shortcut help dialog. */
class ShortcutHelpState {
	open = $state(false);

	show = () => (this.open = true);
	hide = () => (this.open = false);
	toggle = () => (this.open = !this.open);
}

export const shortcutHelp = new ShortcutHelpState();
