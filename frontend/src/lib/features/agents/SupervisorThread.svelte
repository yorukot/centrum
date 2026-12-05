<script lang="ts">
	import { tick, untrack } from 'svelte';
	import { MessageSquareText, SendHorizontal } from '@lucide/svelte';
	import { ApiError, realtime, toProblem } from '$lib/api';
	import Avatar from '$lib/components/ui/Avatar.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import EmptyState from '$lib/components/ui/EmptyState.svelte';
	import Markdown from '$lib/components/ui/Markdown.svelte';
	import RelativeTime from '$lib/components/ui/RelativeTime.svelte';
	import SkeletonList from '$lib/components/ui/SkeletonList.svelte';
	import Textarea from '$lib/components/ui/Textarea.svelte';
	import LoadError from '$lib/features/common/LoadError.svelte';
	import { cn, randomId, userAvatarUrl } from '$lib/utils';
	import type { Agent } from './agents';
	import {
		listSupervisorMessages,
		postSupervisorMessage,
		type SupervisorMessage
	} from './supervisors';

	/**
	 * The thread between a supervisor and its owner: the supervisor's reports and the owner's
	 * instructions, oldest first, with new ones arriving live. Only the owner may write, because
	 * the supervisor acts on the owner's machine.
	 */
	interface Props {
		supervisor: Agent;
		/** The owner, and the supervisor is not archived. */
		canPost: boolean;
		/** Bind to focus the composer (`c`). */
		textarea?: HTMLTextAreaElement | null;
	}

	let { supervisor, canPost, textarea = $bindable(null) }: Props = $props();

	const PAGE = 50;

	let messages = $state.raw<SupervisorMessage[]>([]);
	let loading = $state(true);
	let loadError = $state<ApiError | null>(null);
	let olderCursor = $state<number | null>(null);
	let hasOlder = $state(false);
	let loadingOlder = $state(false);
	let scroller = $state<HTMLElement | null>(null);

	const supervisorId = $derived(supervisor.id);

	async function load() {
		const id = supervisorId;
		loading = true;
		loadError = null;
		try {
			const page = await listSupervisorMessages(id, { limit: PAGE });
			if (id !== supervisorId) return;
			messages = page.items;
			hasOlder = page.has_more;
			olderCursor = page.prev_cursor;
			await scrollToEnd();
		} catch (e) {
			loadError = e instanceof ApiError ? e : new ApiError(toProblem(e));
		} finally {
			loading = false;
		}
	}

	async function loadOlder() {
		if (!olderCursor || loadingOlder) return;
		loadingOlder = true;
		const el = scroller;
		const fromBottom = el ? el.scrollHeight - el.scrollTop : 0;
		try {
			const page = await listSupervisorMessages(supervisorId, {
				before: olderCursor,
				limit: PAGE
			});
			merge(page.items);
			hasOlder = page.has_more;
			olderCursor = page.prev_cursor;
			// Keep the reader where they were.
			await tick();
			if (el) el.scrollTop = el.scrollHeight - fromBottom;
		} catch {
			// The button stays; trying again is safe.
		} finally {
			loadingOlder = false;
		}
	}

	/** Add messages once each, in `seq` order. */
	function merge(items: readonly SupervisorMessage[]) {
		const known = new Set(messages.map((m) => m.id));
		const fresh = items.filter((m) => !known.has(m.id));
		if (!fresh.length) return;
		messages = [...messages, ...fresh].sort((a, b) => a.seq - b.seq);
	}

	function nearEnd(): boolean {
		const el = scroller;
		return !el || el.scrollHeight - el.scrollTop - el.clientHeight < 80;
	}

	async function scrollToEnd() {
		await tick();
		if (scroller) scroller.scrollTop = scroller.scrollHeight;
	}

	async function append(message: SupervisorMessage, follow: boolean) {
		merge([message]);
		if (follow) await scrollToEnd();
	}

	$effect(() => {
		void supervisorId;
		untrack(() => {
			messages = [];
			void load();
		});
	});

	$effect(() => {
		const offs = [
			realtime.on('supervisor.message.created', (e) => {
				const message = e.data.message;
				if (message.supervisor_id === supervisorId) void append(message, nearEnd());
			}),
			// No replay after a dropped stream: reload the newest page.
			realtime.onReconnect(() => void load())
		];
		return () => offs.forEach((off) => off());
	});

	// Composer
	let content = $state('');
	let preview = $state(false);
	let sending = $state(false);
	let sendError = $state<string | null>(null);
	/** One key per draft: a retry after a timeout returns the original instead of a duplicate. */
	let idempotencyKey = $state(randomId());
	const canSend = $derived(canPost && content.trim().length > 0 && !sending);

	async function send() {
		if (!canSend) return;
		sending = true;
		sendError = null;
		try {
			const message = await postSupervisorMessage(supervisorId, content, idempotencyKey);
			content = '';
			preview = false;
			idempotencyKey = randomId();
			await append(message, true);
		} catch (e) {
			// Keep the draft and the key: sending again is safe.
			sendError =
				e instanceof ApiError && e.is('validation')
					? Object.values(e.fieldErrors).join(' ') || e.message
					: e instanceof Error
						? e.message
						: 'Could not send';
		} finally {
			sending = false;
		}
	}

	function onkeydown(event: KeyboardEvent) {
		if (event.key === 'Enter' && (event.metaKey || event.ctrlKey)) {
			event.preventDefault();
			void send();
		}
		if (event.key === 'Escape') textarea?.blur();
	}
</script>

<div class="flex flex-col overflow-hidden rounded-lg border border-border">
	{#if loading && !messages.length}
		<SkeletonList rows={3} />
	{:else if loadError && !messages.length}
		<LoadError error={loadError} what="the thread" size="sm" onRetry={() => void load()} />
	{:else if !messages.length}
		<EmptyState
			size="sm"
			icon={MessageSquareText}
			title="No reports yet"
			description="{supervisor.name} posts here when something changes in its fleet.{canPost
				? ' Write an instruction below; it reads it at its next check-in.'
				: ''}"
		/>
	{:else}
		<div bind:this={scroller} class="flex max-h-[32rem] flex-col overflow-y-auto py-1.5">
			{#if hasOlder}
				<div class="flex justify-center py-1">
					<Button variant="ghost" size="xs" loading={loadingOlder} onclick={loadOlder}>
						Show older
					</Button>
				</div>
			{/if}
			{#each messages as message (message.id)}
				{@render item(message)}
			{/each}
		</div>
	{/if}

	{#if canPost}
		<div
			class={cn(
				'm-2 flex flex-col rounded-lg border border-control-border bg-input shadow-xs transition-[border-color,box-shadow] duration-100 focus-within:border-accent focus-within:ring-3 focus-within:ring-accent-subtle',
				sendError && 'border-danger'
			)}
		>
			{#if preview}
				<div class="min-h-[64px] px-3 py-2.5">
					{#if content.trim()}
						<Markdown {content} class="text-sm" />
					{:else}
						<p class="text-sm text-faint">Nothing to preview</p>
					{/if}
				</div>
			{:else}
				<Textarea
					bind:ref={textarea}
					bind:value={content}
					variant="ghost"
					minRows={2}
					maxRows={12}
					maxlength={65536}
					placeholder="Tell {supervisor.name} what to do… Markdown supported"
					aria-label="Instruction for {supervisor.name}"
					class="resize-none px-3 py-2.5 shadow-none"
					{onkeydown}
				/>
			{/if}
			<div class="flex items-center gap-1 border-t border-border/70 py-1.5 pr-1.5 pl-3">
				<span class="min-w-0 flex-1 truncate text-2xs text-faint">
					{#if sendError}
						<span role="alert" class="text-xs text-danger" title={sendError}>{sendError}</span>
					{:else}
						It reads instructions at its next check-in.
					{/if}
				</span>
				<button
					type="button"
					class={cn(
						'h-7 rounded-md px-2 text-xs hover:bg-surface-hover',
						preview ? 'text-fg' : 'text-muted'
					)}
					onclick={() => (preview = !preview)}
					aria-pressed={preview}
				>
					{preview ? 'Edit' : 'Preview'}
				</button>
				<Button
					variant="primary"
					size="sm"
					icon={SendHorizontal}
					loading={sending}
					disabled={!canSend}
					onclick={send}
					tooltip="Send to {supervisor.name}"
					shortcut="mod+enter"
				>
					{sendError ? 'Retry' : 'Send'}
				</Button>
			</div>
		</div>
	{:else}
		<p class="border-t border-border bg-bg-subtle px-3 py-2 text-xs text-muted">
			{#if supervisor.archived_at}
				This supervisor is archived, so it gets no more instructions.
			{:else}
				Only {supervisor.owner.display_name} can give {supervisor.name} instructions: it acts on their
				machine.
			{/if}
		</p>
	{/if}
</div>

{#snippet item(message: SupervisorMessage)}
	{@const human = message.sender_kind === 'human'}
	<article
		class="group/msg flex gap-3 px-3 py-2.5 hover:bg-surface-hover/60"
		aria-label="{human ? (message.sender?.display_name ?? 'Someone') : supervisor.name}: {human
			? 'instruction'
			: 'report'}"
	>
		<div class="pt-px">
			{#if human && message.sender}
				<Avatar
					name={message.sender.display_name}
					src={userAvatarUrl(message.sender)}
					colorKey={message.sender.id}
					size="md"
				/>
			{:else if human}
				<Avatar name="?" size="md" />
			{:else}
				<Avatar name={supervisor.name} kind="agent" colorKey={supervisor.id} size="md" />
			{/if}
		</div>
		<div class="flex min-w-0 flex-1 flex-col gap-1">
			<header class="flex min-h-5 flex-wrap items-center gap-x-1.5 gap-y-0.5 text-sm">
				<span class="font-medium text-fg">
					{human ? (message.sender?.display_name ?? 'Former member') : supervisor.name}
				</span>
				<span class="text-xs text-faint">{human ? 'instruction' : 'report'}</span>
				<span class="text-xs text-faint">·</span>
				<RelativeTime date={message.created_at} class="text-xs text-faint" />
				<span class="tabular text-2xs text-faint opacity-0 group-hover/msg:opacity-100">
					#{message.seq}
				</span>
			</header>
			<div class={cn('min-w-0', human && 'border-l-2 border-accent/60 pl-3')}>
				<Markdown content={message.content} class="text-sm" />
			</div>
		</div>
	</article>
{/snippet}
