<script lang="ts" module>
	import type { IconComponent } from './types';

	export interface SelectOption {
		value: string;
		label: string;
		icon?: IconComponent;
		/** Muted secondary text in the menu. */
		description?: string;
		disabled?: boolean;
	}
</script>

<script lang="ts">
	import { Select } from 'bits-ui';
	import { Check, ChevronDown } from '@lucide/svelte';
	import { cn } from '$lib/utils';
	import { buttonClass } from './Button.svelte';
	import { menuContentClass, menuIconClass, menuItemClass } from './menu/styles';

	interface Props {
		options: SelectOption[];
		value?: string;
		onValueChange?: (value: string) => void;
		placeholder?: string;
		size?: 'sm' | 'md';
		disabled?: boolean;
		/** Form field name (renders a hidden input). */
		name?: string;
		id?: string;
		/** Accessible label when there is no visible <label for>. */
		'aria-label'?: string;
		class?: string;
		contentClass?: string;
	}

	let {
		options,
		value = $bindable(''),
		onValueChange,
		placeholder = 'Select…',
		size = 'md',
		disabled = false,
		name,
		id,
		'aria-label': ariaLabel,
		class: className,
		contentClass
	}: Props = $props();

	const selected = $derived(options.find((o) => o.value === value));
	const items = $derived(options.map(({ value, label, disabled }) => ({ value, label, disabled })));
</script>

<Select.Root type="single" bind:value {onValueChange} {items} {disabled} {name}>
	<Select.Trigger
		{id}
		aria-label={ariaLabel}
		class={buttonClass({
			variant: 'secondary',
			size: size === 'md' ? 'md' : 'sm',
			class: cn('justify-between gap-2 font-normal', size === 'md' ? 'px-2.5' : 'px-2', className)
		})}
	>
		<span class="flex min-w-0 items-center gap-2">
			{#if selected?.icon}
				<selected.icon class={menuIconClass} />
			{/if}
			<span class={cn('truncate', !selected && 'text-faint')}>
				{selected?.label ?? placeholder}
			</span>
		</span>
		<ChevronDown class="size-3.5 text-faint" />
	</Select.Trigger>
	<Select.Portal>
		<Select.Content
			sideOffset={4}
			class={cn(menuContentClass, 'min-w-(--bits-select-anchor-width)', contentClass)}
		>
			<Select.Viewport>
				{#each options as option (option.value)}
					<Select.Item
						value={option.value}
						label={option.label}
						disabled={option.disabled}
						class={cn(menuItemClass, option.description && 'h-auto py-1.5')}
					>
						{#snippet children({ selected })}
							{#if option.icon}
								<option.icon class={menuIconClass} />
							{/if}
							<span class="flex min-w-0 flex-1 flex-col">
								<span class="truncate">{option.label}</span>
								{#if option.description}
									<span class="truncate text-xs text-muted">{option.description}</span>
								{/if}
							</span>
							<Check class={cn('size-4 text-fg', !selected && 'invisible')} />
						{/snippet}
					</Select.Item>
				{/each}
			</Select.Viewport>
		</Select.Content>
	</Select.Portal>
</Select.Root>
