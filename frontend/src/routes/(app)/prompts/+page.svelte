<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { untrack } from 'svelte';
	import {
		Copy,
		Ellipsis,
		NotebookText,
		Pencil,
		Plus,
		Search,
		Star,
		StarOff,
		Trash2
	} from '@lucide/svelte';
	import { api, notifyError, unwrap } from '$lib/api';
	import { realtime } from '$lib/api/events';
	import Page from '$lib/components/shell/Page.svelte';
	import Avatar from '$lib/components/ui/Avatar.svelte';
	import Badge from '$lib/components/ui/Badge.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import ConfirmDialog from '$lib/components/ui/ConfirmDialog.svelte';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu';
	import EmptyState from '$lib/components/ui/EmptyState.svelte';
	import Input from '$lib/components/ui/Input.svelte';
	import List from '$lib/components/ui/List.svelte';
	import ListRow from '$lib/components/ui/ListRow.svelte';
	import RelativeTime from '$lib/components/ui/RelativeTime.svelte';
	import SkeletonList from '$lib/components/ui/SkeletonList.svelte';
	import { toast } from '$lib/components/ui/toast';
	import LoadError from '$lib/features/common/LoadError.svelte';
	import PromptEditorDialog from '$lib/features/prompts/PromptEditorDialog.svelte';
	import {
		copyPrompt,
		DEFAULT_PROMPT_HINT,
		listPrompts,
		plainExcerpt,
		setDefaultPrompt,
		type PromptSummary
	} from '$lib/features/prompts/prompts';
	import { useCommands } from '$lib/keyboard/commands.svelte';
	import { useListNavigation } from '$lib/keyboard/list-navigation.svelte';
	import { useShortcut } from '$lib/keyboard/shortcuts.svelte';
	import { app } from '$lib/stores/app.svelte';
	import { debounce, userAvatarUrl } from '$lib/utils';
	import { Resource } from '$lib/utils/resource.svelte';

	/**
	 * Shared prompts of the workspace: the solving prompts people paste into their agents.
	 * Anyone in the workspace can create, edit and delete them.
	 */
	const prompts = new Resource(() => listPrompts());

	$effect(() => {
		void app.teamId;
		untrack(() => void prompts.reload({ silent: !!prompts.data }));
	});

	// Someone else's edit (or ours from another tab) arrives as `prompt.updated`.
	const refresh = debounce(() => void prompts.reload({ silent: true }), 400);
	$effect(() => {
		const offs = [
			realtime.on('prompt.updated', () => refresh()),
			realtime.onReconnect(() => refresh())
		];
		return () => {
			offs.forEach((off) => off());
			refresh.cancel();
		};
	});

	let query = $state('');
	let editorOpen = $state(false);
	let editingId = $state<string | null>(null);
	let deleteTarget = $state<{ id: string; title: string } | null>(null);
	let deleteOpen = $state(false);

	// `?new=1` (palette "New prompt" from any page) opens the editor once; `?prompt=<id>`
	// (the "your default prompt" links under AGENTS.md) opens that prompt.
	$effect(() => {
		const params = page.url.searchParams;
		const open = params.get('new') === '1' ? null : params.get('prompt');
		if (params.get('new') !== '1' && !open) return;
		void goto('/prompts', { replaceState: true, keepFocus: true, noScroll: true }).then(() =>
			openEditor(open)
		);
	});

	// Your default prompt first, then most recently edited (the server's order).
	const rows = $derived.by(() => {
		const q = query.trim().toLowerCase();
		const items = prompts.data ?? [];
		const matched = !q
			? items
			: items.filter((p) =>
					[p.title, p.excerpt, p.updated_by?.display_name ?? '', p.created_by?.display_name ?? '']
						.join(' ')
						.toLowerCase()
						.includes(q)
				);
		return [...matched].sort((a, b) => Number(b.is_default) - Number(a.is_default));
	});

	async function toggleDefault(prompt: PromptSummary) {
		const saved = await setDefaultPrompt(prompt, !prompt.is_default);
		if (saved) applyDefault(saved);
	}

	// Defaults are personal and not broadcast: patch the list locally (one default per user).
	function applyDefault(saved: { id: string; is_default: boolean }) {
		prompts.set(
			(prompts.data ?? []).map((p) =>
				p.id === saved.id
					? { ...p, is_default: saved.is_default }
					: saved.is_default
						? { ...p, is_default: false }
						: p
			)
		);
	}

	function openEditor(id: string | null) {
		editingId = id;
		editorOpen = true;
	}

	function askDelete(prompt: { id: string; title: string }) {
		deleteTarget = { id: prompt.id, title: prompt.title };
		deleteOpen = true;
	}

	async function remove() {
		const target = deleteTarget;
		if (!target) return;
		try {
			await unwrap(
				api.DELETE('/prompts/{promptId}', { params: { path: { promptId: target.id } } })
			);
		} catch (e) {
			notifyError(e, 'Could not delete the prompt');
			throw e;
		}
		prompts.set((prompts.data ?? []).filter((p) => p.id !== target.id));
		toast.success(`Deleted “${target.title}”`);
	}

	const nav = useListNavigation<PromptSummary>({
		items: () => rows,
		getId: (p) => p.id,
		onOpen: (p) => openEditor(p.id),
		group: 'Prompts'
	});

	useShortcut({
		id: 'prompts:create',
		keys: 'c',
		description: 'New prompt',
		group: 'Prompts',
		handler: () => openEditor(null)
	});

	useCommands(() => {
		const focused = nav.focusedItem;
		return focused
			? [
					{
						id: 'prompts.copy-focused',
						label: `Copy “${focused.title}”`,
						group: 'Prompts',
						icon: Copy,
						keywords: ['clipboard', 'prompt'],
						run: () => copyPrompt(focused.id, focused.title)
					},
					{
						id: 'prompts.default-focused',
						label: focused.is_default
							? `Remove “${focused.title}” as your default`
							: `Set “${focused.title}” as your default`,
						group: 'Prompts',
						icon: focused.is_default ? StarOff : Star,
						keywords: ['default', 'agents.md', 'instructions'],
						run: () => void toggleDefault(focused)
					},
					{
						id: 'prompts.edit-focused',
						label: `Edit “${focused.title}”`,
						group: 'Prompts',
						icon: Pencil,
						run: () => openEditor(focused.id)
					},
					{
						id: 'prompts.delete-focused',
						label: `Delete “${focused.title}”…`,
						group: 'Prompts',
						icon: Trash2,
						run: () => askDelete(focused)
					}
				]
			: [];
	});

	function stop(event: Event) {
		event.preventDefault();
		event.stopPropagation();
	}
</script>

<Page breadcrumbs={[{ label: 'Prompts', icon: NotebookText }]}>
	{#snippet actions()}
		<Button
			variant="primary"
			size="sm"
			icon={Plus}
			tooltip="New prompt"
			shortcut="c"
			onclick={() => openEditor(null)}
		>
			New prompt
		</Button>
	{/snippet}
	{#snippet toolbar()}
		<Input
			bind:value={query}
			icon={Search}
			size="sm"
			variant="ghost"
			placeholder="Filter prompts…"
			aria-label="Filter prompts"
			data-filter-input
			class="max-w-72"
			onkeydown={(e) => {
				if (e.key === 'Escape') {
					query = '';
					(e.currentTarget as HTMLInputElement).blur();
				}
			}}
		/>
		<span class="hidden min-w-0 truncate text-xs text-faint lg:block">{DEFAULT_PROMPT_HINT}</span>
		<span class="flex-1"></span>
		{#if prompts.data}
			<span class="tabular text-xs text-faint">
				{rows.length}
				{rows.length === 1 ? 'prompt' : 'prompts'}
			</span>
		{/if}
	{/snippet}

	{#if prompts.loading && !prompts.data}
		<SkeletonList rows={6} />
	{:else if prompts.error && !prompts.data}
		<LoadError error={prompts.error} what="prompts" onRetry={() => void prompts.reload()} />
	{:else if (prompts.data ?? []).length === 0}
		<EmptyState
			icon={NotebookText}
			title="No prompts yet"
			description="Keep the solving prompts you give your agents here, so everyone in the workspace uses the same ones. Copy one and paste it into the agent's session."
		>
			<Button variant="primary" size="sm" icon={Plus} onclick={() => openEditor(null)}>
				New prompt
			</Button>
		</EmptyState>
	{:else if rows.length === 0}
		<EmptyState
			icon={Search}
			size="sm"
			title="No matching prompts"
			description="Nothing matches “{query}”."
		>
			<Button size="sm" onclick={() => (query = '')}>Clear filter</Button>
		</EmptyState>
	{:else}
		<List label="Prompts" class="pb-16">
			{#each rows as prompt (prompt.id)}
				{@const editor = prompt.updated_by ?? prompt.created_by}
				<ListRow
					{...nav.rowProps(prompt)}
					class="cursor-default gap-3"
					onclick={() => openEditor(prompt.id)}
				>
					<NotebookText class="size-4 shrink-0 text-faint" />
					<span class="flex min-w-0 flex-1 items-baseline gap-2.5">
						<span class="max-w-[45%] shrink-0 truncate font-medium text-fg">{prompt.title}</span>
						{#if prompt.is_default}
							<Badge tone="accent" icon={Star} class="shrink-0 self-center">Your default</Badge>
						{/if}
						<span class="min-w-0 truncate text-xs text-muted">{plainExcerpt(prompt.excerpt)}</span>
					</span>
					<span
						class="hidden w-40 shrink-0 items-center gap-1.5 text-xs text-muted md:flex"
						title={editor ? `Last edited by ${editor.display_name}` : undefined}
					>
						{#if editor}
							<Avatar
								name={editor.display_name}
								src={userAvatarUrl(editor)}
								colorKey={editor.id}
								size="xs"
							/>
							<span class="truncate">
								{editor.id === app.user?.id ? 'You' : editor.display_name}
							</span>
						{:else}
							<span class="text-faint">—</span>
						{/if}
					</span>
					<RelativeTime
						date={prompt.updated_at}
						prefix="edited"
						class="hidden w-24 shrink-0 text-right text-xs text-muted sm:block"
					/>
					<!-- Row actions: must not open the editor. -->
					<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
					<span
						class="flex shrink-0 items-center gap-0.5 opacity-0 group-hover/row:opacity-100 group-data-focused/row:opacity-100 focus-within:opacity-100"
						onclick={stop}
					>
						<Button
							variant="ghost"
							size="xs"
							icon={Copy}
							tooltip="Copy prompt"
							tabindex={-1}
							onclick={() => void copyPrompt(prompt.id, prompt.title)}
						/>
						<DropdownMenu.Root>
							<DropdownMenu.Trigger>
								{#snippet child({ props })}
									<Button
										{...props}
										variant="ghost"
										size="xs"
										icon={Ellipsis}
										aria-label="Prompt actions"
										tabindex={-1}
									/>
								{/snippet}
							</DropdownMenu.Trigger>
							<DropdownMenu.Content align="end" class="w-60">
								<DropdownMenu.Item
									icon={Pencil}
									shortcut="enter"
									onSelect={() => openEditor(prompt.id)}
								>
									Open
								</DropdownMenu.Item>
								<DropdownMenu.Item
									icon={Copy}
									onSelect={() => void copyPrompt(prompt.id, prompt.title)}
								>
									Copy
								</DropdownMenu.Item>
								<DropdownMenu.Item
									icon={prompt.is_default ? StarOff : Star}
									onSelect={() => void toggleDefault(prompt)}
								>
									{prompt.is_default ? 'Remove as your default' : 'Set as your default'}
								</DropdownMenu.Item>
								<DropdownMenu.Separator />
								<DropdownMenu.Item
									variant="danger"
									icon={Trash2}
									onSelect={() => askDelete(prompt)}
								>
									Delete…
								</DropdownMenu.Item>
							</DropdownMenu.Content>
						</DropdownMenu.Root>
					</span>
				</ListRow>
			{/each}
		</List>
	{/if}
</Page>

<PromptEditorDialog
	bind:open={editorOpen}
	promptId={editingId}
	onSaved={(saved) => {
		void prompts.reload({ silent: true });
		toast.success(editingId ? `Saved “${saved.title}”` : `Created “${saved.title}”`);
	}}
	onDelete={(prompt) => askDelete(prompt)}
	onDefaultChange={applyDefault}
/>

<ConfirmDialog
	bind:open={deleteOpen}
	title="Delete “{deleteTarget?.title ?? 'prompt'}”?"
	description="It disappears for everyone in the workspace. Agents that already received it keep their copy."
	confirmLabel="Delete"
	variant="danger"
	onConfirm={remove}
/>
