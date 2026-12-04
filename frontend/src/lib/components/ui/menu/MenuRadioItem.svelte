<script lang="ts">
	import { DropdownMenu, type DropdownMenuRadioItemProps, type WithoutChild } from 'bits-ui';
	import { Check } from '@lucide/svelte';
	import type { Snippet } from 'svelte';
	import type { IconComponent } from '../types';
	import { cn } from '$lib/utils';
	import { menuIconClass, menuItemClass } from './styles';

	type Props = WithoutChild<Omit<DropdownMenuRadioItemProps, 'children'>> & {
		icon?: IconComponent;
		children?: Snippet;
	};

	let {
		icon: Icon,
		class: className,
		ref = $bindable(null),
		children: labelContent,
		...rest
	}: Props = $props();
</script>

<DropdownMenu.RadioItem bind:ref class={cn(menuItemClass, className)} {...rest}>
	{#snippet children({ checked })}
		{#if Icon}
			<Icon class={menuIconClass} />
		{/if}
		<span class="min-w-0 flex-1 truncate">{@render labelContent?.()}</span>
		<Check class={cn('size-4 shrink-0 text-fg', !checked && 'invisible')} />
	{/snippet}
</DropdownMenu.RadioItem>
