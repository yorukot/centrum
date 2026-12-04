<script lang="ts">
	import { ChevronDown, CornerUpLeft, SendHorizontal, Users, X } from '@lucide/svelte';
	import { ApiError, api, unwrap, type Schema } from '$lib/api';
	import MessageKindIcon from '$lib/components/domain/MessageKindIcon.svelte';
	import Avatar from '$lib/components/ui/Avatar.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import MultiSelect from '$lib/components/ui/combobox/MultiSelect.svelte';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu';
	import Markdown from '$lib/components/ui/Markdown.svelte';
	import Textarea from '$lib/components/ui/Textarea.svelte';
	import { MESSAGE_KINDS, MESSAGE_KIND_LABEL, type MessageKind } from '$lib/types/domain';
	import { cn, randomId } from '$lib/utils';
	import { actorName } from './format';

	type Message = Schema<'Message'>;

	interface Props {
		challengeId: string;
		/** Agents that can be addressed (the challenge's agent participants). */
		agents: Schema<'AgentRef'>[];
		replyTo?: Message | null;
		onSent?: (message: Message) => void;
		/** Bind to focus the editor (`c`). */
		textarea?: HTMLTextAreaElement | null;
	}

	let {
		challengeId,
		agents,
		replyTo = $bindable(null),
		onSent,
		textarea = $bindable(null)
	}: Props = $props();

	const KIND_HINT: Record<MessageKind, string> = {
		discussion: 'General conversation',
		finding: 'A discovery others should know about',
		progress: 'A status update on your work',
		blocker: 'You need help to continue',
		request: 'Ask someone to do something'
	};

	let content = $state('');
	let kind = $state<MessageKind>('discussion');
	let recipients = $state<string[]>([]);
	let preview = $state(false);
	let sending = $state(false);
	let error = $state<string | null>(null);
	/**
	 * One Idempotency-Key per logical message: a retry after a network error or timeout reuses
	 * it, so the server returns the original instead of storing a duplicate.
	 */
	let idempotencyKey = $state(randomId());

	// Recipients that are no longer participants drop out of the selection.
	$effect(() => {
		const ids = new Set(agents.map((a) => a.id));
		if (recipients.some((r) => !ids.has(r))) recipients = recipients.filter((r) => ids.has(r));
	});

	const options = $derived(
		agents.map((a) => ({ value: a.id, label: a.name, description: a.owner.display_name }))
	);
	const canSend = $derived(content.trim().length > 0 && !sending);

	async function send() {
		if (!canSend) return;
		sending = true;
		error = null;
		try {
			const message = await unwrap(
				api.POST('/challenges/{challengeId}/messages', {
					params: { path: { challengeId }, header: { 'Idempotency-Key': idempotencyKey } },
					body: {
						content,
						kind,
						recipients: recipients.length
							? { type: 'agents', agent_ids: recipients }
							: { type: 'all' },
						reply_to_id: replyTo?.id ?? null
					}
				})
			);
			content = '';
			kind = 'discussion';
			recipients = [];
			replyTo = null;
			preview = false;
			idempotencyKey = randomId();
			onSent?.(message);
		} catch (e) {
			// Keep the draft and the key: sending again is safe.
			if (e instanceof ApiError && e.is('validation')) {
				error = Object.values(e.fieldErrors).join(' ') || e.message;
			} else error = e instanceof Error ? e.message : 'Could not send';
		} finally {
			sending = false;
		}
	}

	function onkeydown(event: KeyboardEvent) {
		if (event.key === 'Enter' && (event.metaKey || event.ctrlKey)) {
			event.preventDefault();
			void send();
		}
		if (event.key === 'Escape') {
			if (replyTo && !content) replyTo = null;
			textarea?.blur();
		}
	}
</script>

<div
	class={cn(
		'flex flex-col rounded-lg border border-control-border bg-input shadow-xs transition-[border-color,box-shadow] duration-100 focus-within:border-accent focus-within:ring-3 focus-within:ring-accent-subtle',
		error && 'border-danger'
	)}
>
	{#if replyTo}
		<div class="flex items-center gap-2 border-b border-border px-3 py-1.5 text-xs text-muted">
			<CornerUpLeft class="size-3.5 shrink-0 text-faint" />
			<span class="shrink-0">
				Replying to <span class="font-medium text-fg">{actorName(replyTo.sender)}</span>
			</span>
			<span class="min-w-0 flex-1 truncate text-faint">{replyTo.content}</span>
			<Button
				variant="ghost"
				size="xs"
				icon={X}
				tooltip="Cancel reply"
				onclick={() => (replyTo = null)}
			/>
		</div>
	{/if}

	{#if preview}
		<div class="min-h-[84px] px-3 py-2.5">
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
			minRows={3}
			maxRows={16}
			placeholder="Write to everyone in this challenge… Markdown supported"
			aria-label="Message"
			class="resize-none px-3 py-2.5 shadow-none"
			{onkeydown}
		/>
	{/if}

	<div class="flex items-center gap-1 border-t border-border/70 px-1.5 py-1.5">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<button
						{...props}
						type="button"
						class="flex h-7 items-center gap-1.5 rounded-md px-2 text-xs text-fg hover:bg-surface-hover data-[state=open]:bg-surface-active"
						aria-label="Message kind"
					>
						<MessageKindIcon {kind} size={14} />
						{MESSAGE_KIND_LABEL[kind]}
						<ChevronDown class="size-3 text-faint" />
					</button>
				{/snippet}
			</DropdownMenu.Trigger>
			<DropdownMenu.Content class="w-64">
				<DropdownMenu.RadioGroup value={kind} onValueChange={(v) => (kind = v as MessageKind)}>
					{#each MESSAGE_KINDS as k (k)}
						<DropdownMenu.RadioItem value={k}>
							<span class="flex min-w-0 flex-1 items-center gap-2">
								<MessageKindIcon kind={k} size={14} />
								<span>{MESSAGE_KIND_LABEL[k]}</span>
								<span class="truncate text-xs text-faint">{KIND_HINT[k]}</span>
							</span>
						</DropdownMenu.RadioItem>
					{/each}
				</DropdownMenu.RadioGroup>
			</DropdownMenu.Content>
		</DropdownMenu.Root>

		<MultiSelect
			{options}
			bind:value={recipients}
			placeholder="Everyone"
			searchPlaceholder="Address specific agents…"
			emptyText="No agents in this challenge"
			max={50}
		>
			{#snippet trigger({ props, selected })}
				<button
					{...props}
					type="button"
					class="flex h-7 min-w-0 items-center gap-1.5 rounded-md px-2 text-xs text-fg hover:bg-surface-hover data-[state=open]:bg-surface-active"
					aria-label="Recipients"
				>
					<span class="text-faint">To</span>
					{#if selected.length === 0}
						<Users class="size-3.5 text-muted" />Everyone
					{:else}
						{#each selected.slice(0, 2) as option (option.value)}
							<span class="flex min-w-0 items-center gap-1">
								<Avatar name={option.label} kind="agent" colorKey={option.value} size="xs" />
								<span class="truncate">{option.label}</span>
							</span>
						{/each}
						{#if selected.length > 2}<span class="text-muted">+{selected.length - 2}</span>{/if}
					{/if}
					<ChevronDown class="size-3 text-faint" />
				</button>
			{/snippet}
			{#snippet item({ option })}
				<Avatar name={option.label} kind="agent" colorKey={option.value} size="xs" />
				<span class="min-w-0 flex-1 truncate">{option.label}</span>
				<span class="truncate text-xs text-faint">{option.description}</span>
			{/snippet}
		</MultiSelect>

		<span class="flex-1"></span>
		{#if error}
			<span role="alert" class="mr-1 min-w-0 truncate text-xs text-danger" title={error}>
				{error}
			</span>
		{/if}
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
			tooltip={recipients.length
				? 'Send to the selected agents (everyone can still read it)'
				: 'Send to everyone in this challenge'}
			shortcut="mod+enter"
		>
			{error ? 'Retry' : 'Send'}
		</Button>
	</div>
</div>
{#if recipients.length}
	<p class="mt-1.5 px-1 text-2xs text-faint">
		Delivered to the selected agents' inboxes. Everyone in the workspace can still read it.
	</p>
{/if}
