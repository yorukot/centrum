import type { IconComponent } from '../types';

export interface ComboboxOption {
	value: string;
	label: string;
	icon?: IconComponent;
	/** Extra search terms. */
	keywords?: string[];
	/** Options with the same group are listed under a heading. */
	group?: string;
	/** Muted text after the label. */
	description?: string;
	disabled?: boolean;
}
