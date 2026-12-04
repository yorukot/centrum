<script lang="ts">
	import { Command, Dialog, computeCommandScore } from 'bits-ui';
	import { ChevronRight, Search } from '@lucide/svelte';
	import Kbd from '$lib/components/ui/Kbd.svelte';
	import { cn } from '$lib/utils';
	import { commands, groupCommands, palette, runCommand } from './commands.svelte';
	import { useShortcutScope } from './shortcuts.svelte';

	let search = $state('');
	let highlighted = $state('');

	const page = $derived(palette.pages.at(-1));
	const groups = $derived(
		groupCommands(page ? page.commands().filter((c) => !c.when || c.when()) : commands.all)
	);

	// Fresh input whenever the palette opens or the page changes.
	$effect(() => {
		void palette.open;
		void palette.pages;
		search = '';
	});

	useShortcutScope('modal', () => palette.open);

	const headingClass = 'px-2.5 pt-2 pb-1 text-2xs font-medium text-faint select-none';
	const itemClass =
		'flex h-9 cursor-default items-center gap-3 rounded-md px-2.5 text-sm outline-none select-none data-disabled:opacity-50 data-selected:bg-surface-hover';

	// keywords[0] is the label; rank on it first, then synonyms and group name.
	function filter(_value: string, query: string, keywords?: string[]) {
		const [label = '', ...rest] = keywords ?? [];
		return computeCommandScore(label, query, rest);
	}

	function onInputKeydown(event: KeyboardEvent) {
		if (event.key === 'Backspace' && search === '' && palette.pages.length > 0) {
			event.preventDefault();
			palette.pop();
		}
	}
</script>

<Dialog.Root bind:open={palette.open}>
	<Dialog.Portal>
		<Dialog.Overlay class="fixed inset-0 z-50 animate-fade-in bg-overlay/60" />
		<Dialog.Content
			class="fixed top-[14vh] left-1/2 z-50 w-[min(640px,calc(100vw-2rem))] -translate-x-1/2 animate-dialog-in overflow-hidden rounded-xl border border-border bg-surface text-fg shadow-dialog outline-none"
			onEscapeKeydown={(event) => {
				if (palette.pop()) event.preventDefault();
			}}
		>
			<Dialog.Title class="sr-only">Command palette</Dialog.Title>
			<Command.Root {filter} loop bind:value={highlighted} label="Command palette">
				<div class="flex h-12 items-center gap-2.5 border-b border-border px-4">
					<Search class="size-4 text-faint" />
					{#if page}
						<span
							class="inline-flex h-5 shrink-0 items-center rounded-sm bg-surface-active px-1.5 text-2xs font-medium text-muted"
						>
							{page.title}
						</span>
					{/if}
					<Command.Input
						bind:value={search}
						onkeydown={onInputKeydown}
						placeholder={page?.placeholder ?? 'Type a command…'}
						class="h-full min-w-0 flex-1 bg-transparent text-base text-fg outline-none placeholder:text-faint"
					/>
				</div>
				<Command.List class="max-h-[min(420px,52vh)] overflow-y-auto overscroll-contain p-1.5">
					<Command.Viewport>
						<Command.Empty class="py-10 text-center text-sm text-muted">
							No matching commands
						</Command.Empty>
						{#each groups as group (group.name)}
							<Command.Group value={group.name} class="not-first:mt-1">
								<Command.GroupHeading class={headingClass}>
									{group.name}
								</Command.GroupHeading>
								<Command.GroupItems>
									{#each group.commands as command (command.id)}
										<Command.Item
											value={command.id}
											keywords={[command.label, ...(command.keywords ?? []), group.name]}
											onSelect={() => void runCommand(command)}
											class={itemClass}
										>
											{#if command.icon}
												<command.icon class="size-4 text-muted" />
											{:else}
												<span class="size-4"></span>
											{/if}
											<span class="min-w-0 truncate">{command.label}</span>
											{#if command.hint}
												<span class="truncate text-xs text-faint">{command.hint}</span>
											{/if}
											<span class="flex-1"></span>
											{#if command.shortcut}
												<Kbd keys={command.shortcut} variant="subtle" />
											{/if}
											{#if command.children}
												<ChevronRight class="size-3.5 text-faint" />
											{/if}
										</Command.Item>
									{/each}
								</Command.GroupItems>
							</Command.Group>
						{/each}
					</Command.Viewport>
				</Command.List>
				<div
					class={cn(
						'flex h-9 items-center gap-4 border-t border-border bg-bg-subtle px-4 text-2xs text-faint select-none'
					)}
				>
					<span class="flex items-center gap-1.5">
						<Kbd keys="up" /><Kbd keys="down" /> navigate
					</span>
					<span class="flex items-center gap-1.5"><Kbd keys="enter" /> run</span>
					{#if page}
						<span class="flex items-center gap-1.5"><Kbd keys="backspace" /> back</span>
					{/if}
					<span class="flex-1"></span>
					<span class="flex items-center gap-1.5"><Kbd keys="esc" /> close</span>
				</div>
			</Command.Root>
		</Dialog.Content>
	</Dialog.Portal>
</Dialog.Root>
