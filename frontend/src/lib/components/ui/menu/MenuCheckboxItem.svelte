<script lang="ts">
	import { DropdownMenu, type DropdownMenuCheckboxItemProps, type WithoutChild } from 'bits-ui';
	import { Check, Minus } from '@lucide/svelte';
	import type { Snippet } from 'svelte';
	import type { IconComponent } from '../types';
	import { cn } from '$lib/utils';
	import { menuIconClass, menuItemClass } from './styles';

	type Props = WithoutChild<Omit<DropdownMenuCheckboxItemProps, 'children'>> & {
		icon?: IconComponent;
		children?: Snippet;
	};

	let {
		checked = $bindable(false),
		indeterminate = $bindable(false),
		icon: Icon,
		class: className,
		ref = $bindable(null),
		children: labelContent,
		...rest
	}: Props = $props();
</script>

<DropdownMenu.CheckboxItem
	bind:ref
	bind:checked
	bind:indeterminate
	closeOnSelect={false}
	class={cn(menuItemClass, className)}
	{...rest}
>
	{#snippet children({ checked, indeterminate })}
		<span
			class={cn(
				'grid size-3.5 place-items-center rounded-[4px] border border-border-strong text-accent-fg',
				(checked || indeterminate) && 'border-accent bg-accent'
			)}
		>
			{#if indeterminate}
				<Minus class="size-3" strokeWidth={3} />
			{:else if checked}
				<Check class="size-3" strokeWidth={3} />
			{/if}
		</span>
		{#if Icon}
			<Icon class={menuIconClass} />
		{/if}
		<span class="min-w-0 flex-1 truncate">{@render labelContent?.()}</span>
	{/snippet}
</DropdownMenu.CheckboxItem>
