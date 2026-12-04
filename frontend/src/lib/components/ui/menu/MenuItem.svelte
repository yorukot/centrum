<script lang="ts">
	import { DropdownMenu, type DropdownMenuItemProps, type WithoutChild } from 'bits-ui';
	import { Check } from '@lucide/svelte';
	import type { Snippet } from 'svelte';
	import type { IconComponent } from '../types';
	import { cn } from '$lib/utils';
	import Kbd from '../Kbd.svelte';
	import { menuIconClass, menuItemClass } from './styles';

	type Props = WithoutChild<Omit<DropdownMenuItemProps, 'children'>> & {
		icon?: IconComponent;
		/** Keyboard hint shown on the right (display only). */
		shortcut?: string;
		/** Muted text on the right (e.g. a count or current value). */
		hint?: string;
		variant?: 'default' | 'danger';
		/**
		 * Marks the current choice with a right-aligned check in a fixed slot (never inside the
		 * label, where it could wrap). Leave undefined for plain action items.
		 */
		checked?: boolean;
		children?: Snippet;
	};

	let {
		icon: Icon,
		shortcut,
		hint,
		variant = 'default',
		checked,
		class: className,
		ref = $bindable(null),
		children,
		...rest
	}: Props = $props();
</script>

<DropdownMenu.Item
	bind:ref
	class={cn(
		menuItemClass,
		variant === 'danger' && 'text-danger data-highlighted:bg-danger/10',
		className
	)}
	{...rest}
>
	{#if Icon}
		<Icon class={cn(menuIconClass, variant === 'danger' && 'text-danger')} />
	{/if}
	<span class="min-w-0 flex-1 truncate">{@render children?.()}</span>
	{#if hint}
		<span class="tabular text-xs text-faint">{hint}</span>
	{/if}
	{#if shortcut}
		<Kbd keys={shortcut} variant="subtle" />
	{/if}
	{#if checked !== undefined}
		<Check class={cn('size-4 shrink-0 text-fg', !checked && 'invisible')} />
	{/if}
</DropdownMenu.Item>
