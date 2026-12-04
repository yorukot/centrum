<script lang="ts" module>
	import type { IconComponent } from './types';

	export interface SegmentedOption {
		value: string;
		label?: string;
		icon?: IconComponent;
		/** Accessible label / tooltip for icon-only segments. */
		title?: string;
		disabled?: boolean;
	}
</script>

<script lang="ts">
	import { ToggleGroup } from 'bits-ui';
	import { cn } from '$lib/utils';

	interface Props {
		options: SegmentedOption[];
		value?: string;
		onValueChange?: (value: string) => void;
		size?: 'sm' | 'md';
		'aria-label'?: string;
		class?: string;
	}

	let {
		options,
		value = $bindable(''),
		onValueChange,
		size = 'sm',
		'aria-label': ariaLabel,
		class: className
	}: Props = $props();

	// A segmented control always has exactly one value: ignore attempts to deselect.
	function change(next: string) {
		if (!next) return;
		value = next;
		onValueChange?.(next);
	}
</script>

<ToggleGroup.Root
	type="single"
	bind:value={() => value, change}
	aria-label={ariaLabel}
	class={cn(
		'inline-flex items-center gap-px rounded-md border border-control-border bg-bg-muted p-0.5',
		size === 'sm' ? 'h-7' : 'h-8',
		className
	)}
>
	{#each options as option (option.value)}
		<ToggleGroup.Item
			value={option.value}
			disabled={option.disabled}
			aria-label={option.title ?? option.label}
			title={option.title}
			class={cn(
				'inline-flex h-full items-center justify-center gap-1.5 rounded-[4px] font-medium text-muted transition-colors duration-100 hover:text-fg disabled:opacity-50 data-[state=on]:bg-control data-[state=on]:text-fg data-[state=on]:shadow-[0_0_0_1px_var(--control-border),var(--elevation-xs)]',
				size === 'sm' ? 'px-2 text-xs' : 'px-2.5 text-sm',
				!option.label && (size === 'sm' ? 'w-7 px-0' : 'w-8 px-0')
			)}
		>
			{#if option.icon}
				<option.icon class="size-3.5" />
			{/if}
			{#if option.label}{option.label}{/if}
		</ToggleGroup.Item>
	{/each}
</ToggleGroup.Root>
