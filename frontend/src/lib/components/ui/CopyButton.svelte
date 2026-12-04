<script lang="ts">
	import { Check, Copy } from '@lucide/svelte';
	import type { Snippet } from 'svelte';
	import { copyText } from '$lib/utils';
	import Button, { type ButtonSize, type ButtonVariant } from './Button.svelte';
	import { toast } from './toast';

	interface Props {
		/** Text to copy, or a function producing it at click time. */
		value: string | (() => string);
		/** Tooltip / accessible label. Default "Copy". */
		label?: string;
		/** Optional toast after copying, e.g. "Token copied". */
		toastMessage?: string;
		size?: ButtonSize;
		variant?: ButtonVariant;
		/** Visible text (otherwise icon-only). */
		children?: Snippet;
		class?: string;
	}

	let {
		value,
		label = 'Copy',
		toastMessage,
		size = 'xs',
		variant = 'ghost',
		children,
		class: className
	}: Props = $props();

	let copied = $state(false);
	let timer: ReturnType<typeof setTimeout> | undefined;

	async function copy(event: MouseEvent) {
		event.stopPropagation();
		const ok = await copyText(typeof value === 'function' ? value() : value);
		if (!ok) {
			toast.error('Could not copy to clipboard');
			return;
		}
		copied = true;
		if (toastMessage) toast.success(toastMessage);
		clearTimeout(timer);
		timer = setTimeout(() => (copied = false), 1500);
	}
</script>

<Button
	{variant}
	{size}
	icon={copied ? Check : Copy}
	tooltip={children ? undefined : copied ? 'Copied' : label}
	aria-label={children ? undefined : label}
	onclick={copy}
	class={className}
	{children}
/>
