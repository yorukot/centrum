<script lang="ts">
	import { Checkbox, type CheckboxRootProps, type WithoutChildrenOrChild } from 'bits-ui';
	import { Check, Minus } from '@lucide/svelte';
	import type { Snippet } from 'svelte';
	import { cn } from '$lib/utils';

	type Props = WithoutChildrenOrChild<CheckboxRootProps> & {
		/** Visible label (wraps the box in a <label>). */
		label?: string;
		children?: Snippet;
	};

	let {
		checked = $bindable(false),
		indeterminate = $bindable(false),
		ref = $bindable(null),
		label,
		children,
		class: className,
		...rest
	}: Props = $props();
</script>

{#snippet box()}
	<Checkbox.Root
		bind:ref
		bind:checked
		bind:indeterminate
		class={cn(
			'peer grid size-3.5 shrink-0 place-items-center rounded-[4px] border border-border-strong bg-input text-accent-fg transition-colors duration-100 hover:border-muted disabled:opacity-50 data-[state=checked]:border-accent data-[state=checked]:bg-accent data-[state=indeterminate]:border-accent data-[state=indeterminate]:bg-accent',
			className
		)}
		{...rest}
	>
		{#snippet children({ checked, indeterminate })}
			{#if indeterminate}
				<Minus class="size-3" strokeWidth={3} />
			{:else if checked}
				<Check class="size-3" strokeWidth={3} />
			{/if}
		{/snippet}
	</Checkbox.Root>
{/snippet}

{#if label || children}
	<label class="inline-flex cursor-default items-center gap-2 text-sm text-fg select-none">
		{@render box()}
		{#if label}{label}{:else}{@render children?.()}{/if}
	</label>
{:else}
	{@render box()}
{/if}
