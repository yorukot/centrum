<script lang="ts">
	import { Command, computeCommandScore } from 'bits-ui';
	import { Check, Search } from '@lucide/svelte';
	import type { Snippet } from 'svelte';
	import { cn } from '$lib/utils';
	import { menuHeadingClass, menuIconClass, menuItemClass } from '../menu/styles';
	import type { ComboboxOption } from './types';

	interface Props {
		options: ComboboxOption[];
		isSelected: (value: string) => boolean;
		onSelect: (value: string) => void;
		multiple: boolean;
		searchPlaceholder: string;
		emptyText: string;
		item?: Snippet<[{ option: ComboboxOption; selected: boolean }]>;
		/** Extra content under the list (e.g. "Clear selection"). */
		footer?: Snippet;
	}

	let {
		options,
		isSelected,
		onSelect,
		multiple,
		searchPlaceholder,
		emptyText,
		item,
		footer
	}: Props = $props();

	const groups = $derived.by(() => {
		// Preserve first-seen group order; option lists are small.
		const result: [string, ComboboxOption[]][] = [];
		for (const option of options) {
			const key = option.group ?? '';
			const group = result.find(([k]) => k === key);
			if (group) group[1].push(option);
			else result.push([key, [option]]);
		}
		return result;
	});

	// keywords[0] is the label: rank by label first, then extra keywords.
	function filter(_value: string, search: string, keywords?: string[]) {
		const [label = '', ...rest] = keywords ?? [];
		return computeCommandScore(label, search, rest);
	}
</script>

<Command.Root {filter} loop class="flex flex-col">
	<div class="flex h-9 items-center gap-2 border-b border-border px-2.5">
		<Search class="size-3.5 text-faint" />
		<Command.Input
			placeholder={searchPlaceholder}
			class="h-full min-w-0 flex-1 bg-transparent text-sm text-fg outline-none placeholder:text-faint"
		/>
	</div>
	<Command.List class="max-h-72 overflow-y-auto p-1">
		<Command.Viewport>
			<Command.Empty class="px-2 py-6 text-center text-xs text-muted">{emptyText}</Command.Empty>
			{#each groups as [name, groupOptions] (name)}
				<Command.Group value={name || '__ungrouped'}>
					{#if name}
						<Command.GroupHeading class={menuHeadingClass}>{name}</Command.GroupHeading>
					{/if}
					<Command.GroupItems>
						{#each groupOptions as option (option.value)}
							{@const selected = isSelected(option.value)}
							<Command.Item
								value={option.value}
								keywords={[option.label, ...(option.keywords ?? []), option.description ?? '']}
								disabled={option.disabled}
								onSelect={() => onSelect(option.value)}
								class={cn(menuItemClass, 'data-selected:bg-surface-hover')}
							>
								{#if multiple}
									<span
										class={cn(
											'grid size-3.5 shrink-0 place-items-center rounded-[4px] border border-border-strong text-accent-fg',
											selected && 'border-accent bg-accent'
										)}
									>
										{#if selected}<Check class="size-3" strokeWidth={3} />{/if}
									</span>
								{/if}
								{#if item}
									{@render item({ option, selected })}
								{:else}
									{#if option.icon}<option.icon class={menuIconClass} />{/if}
									<span class="min-w-0 flex-1 truncate">{option.label}</span>
									{#if option.description}
										<span class="truncate text-xs text-faint">{option.description}</span>
									{/if}
								{/if}
								{#if !multiple}
									<Check class={cn('ml-auto size-4 text-fg', !selected && 'invisible')} />
								{/if}
							</Command.Item>
						{/each}
					</Command.GroupItems>
				</Command.Group>
			{/each}
		</Command.Viewport>
	</Command.List>
	{@render footer?.()}
</Command.Root>
