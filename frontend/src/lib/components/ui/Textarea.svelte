<script lang="ts">
	import type { HTMLTextareaAttributes } from 'svelte/elements';
	import { cn } from '$lib/utils';
	import { fieldClass } from './Input.svelte';

	type Props = Omit<HTMLTextareaAttributes, 'value'> & {
		value?: string | null;
		/** Grows with content between these bounds (in lines of 20 px). */
		minRows?: number;
		maxRows?: number;
		variant?: 'default' | 'ghost';
		invalid?: boolean;
		ref?: HTMLTextAreaElement | null;
	};

	let {
		value = $bindable(''),
		minRows = 2,
		maxRows = 12,
		variant = 'default',
		invalid = false,
		ref = $bindable(null),
		class: className,
		...rest
	}: Props = $props();

	const LINE = 20;

	function resize() {
		const el = ref;
		if (!el) return;
		const styles = getComputedStyle(el);
		const borders = parseFloat(styles.borderTopWidth) + parseFloat(styles.borderBottomWidth);
		const padding = parseFloat(styles.paddingTop) + parseFloat(styles.paddingBottom);
		const min = minRows * LINE + padding + borders;
		const max = maxRows * LINE + padding + borders;
		el.style.height = 'auto';
		const content = el.scrollHeight + borders;
		el.style.height = `${Math.min(Math.max(content, min), max)}px`;
		el.style.overflowY = content > max ? 'auto' : 'hidden';
	}

	// Re-measure whenever the value changes (typing, programmatic reset after send).
	$effect(() => {
		void value;
		resize();
	});
</script>

<textarea
	bind:this={ref}
	bind:value
	rows={minRows}
	aria-invalid={invalid || undefined}
	class={fieldClass({
		variant,
		class: cn('h-auto resize-none py-1.5 leading-5', className)
	})}
	{...rest}></textarea>
