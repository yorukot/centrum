import { clsx, type ClassValue as ClsxClassValue } from 'clsx';
import type { ClassValue as SvelteClassValue } from 'svelte/elements';
import { extendTailwindMerge } from 'tailwind-merge';

/**
 * tailwind-merge needs to know Centrum's custom theme keys, otherwise it may treat
 * e.g. `shadow-popover` as a colour and drop the wrong class when merging.
 */
const twMerge = extendTailwindMerge({
	extend: {
		theme: {
			text: ['2xs'],
			shadow: ['popover', 'dialog'],
			spacing: ['sidebar', 'header', 'row']
		}
	}
});

export type ClassInput = ClsxClassValue | SvelteClassValue;

/** Merge class names: conditional (clsx) + conflict-aware (tailwind-merge). */
export function cn(...inputs: ClassInput[]): string {
	return twMerge(clsx(inputs as ClsxClassValue[]));
}
