<script lang="ts">
	import { CornerUpLeft, GitMerge, Link, Paperclip, Reply } from '@lucide/svelte';
	import type { Schema } from '$lib/api';
	import MessageKindBadge from '$lib/components/domain/MessageKindBadge.svelte';
	import Avatar from '$lib/components/ui/Avatar.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import Markdown from '$lib/components/ui/Markdown.svelte';
	import RelativeTime from '$lib/components/ui/RelativeTime.svelte';
	import { cn, userAvatarUrl } from '$lib/utils';
	import { actorName, formatBytes } from './format';
	import ReceiptSummary from './ReceiptSummary.svelte';

	type Message = Schema<'Message'>;

	interface Props {
		message: Message;
		/** Challenge whose page shows the timeline (links, receipts). */
		challengeId: string;
		/** Workspace primary: messages from other merged challenges get a "via" label. */
		workspaceId: string;
		/** Names of the workspace's challenges for "via" labels. */
		challengeNames?: Map<string, string>;
		highlighted?: boolean;
		/** Compact: no reply action (agent view, previews). */
		readonly?: boolean;
		/** Delivery state for one agent (agent view). */
		delivery?: Schema<'MessageDelivery'> | null;
		onReply?: (message: Message) => void;
		onCopyLink?: (message: Message) => void;
		onJumpTo?: (messageId: string) => void;
	}

	let {
		message,
		challengeId,
		workspaceId,
		challengeNames,
		highlighted = false,
		readonly = false,
		delivery = null,
		onReply,
		onCopyLink,
		onJumpTo
	}: Props = $props();

	const sender = $derived(message.sender);
	const origin = $derived(message.origin_challenge_id);
	const via = $derived(
		origin !== workspaceId ? (challengeNames?.get(origin) ?? 'a merged challenge') : null
	);
	const emphasis = $derived(
		message.kind === 'finding' || message.kind === 'blocker' || message.kind === 'request'
	);
	const targeted = $derived(message.recipients.type === 'agents');
</script>

<article
	id="message-{message.id}"
	class={cn(
		'group/msg relative flex scroll-mt-24 gap-3 rounded-lg px-3 py-2.5 transition-[background-color] duration-700',
		highlighted && 'bg-accent-subtle',
		!highlighted && 'hover:bg-surface-hover/60'
	)}
	aria-label="{actorName(sender)}: {message.kind}"
>
	<div class="pt-px">
		{#if sender.kind === 'agent' && sender.agent}
			<a href="/challenges/{challengeId}/agents/{sender.agent.id}" tabindex="-1" aria-hidden="true">
				<Avatar name={sender.agent.name} kind="agent" colorKey={sender.agent.id} size="md" />
			</a>
		{:else if sender.kind === 'human' && sender.user}
			<Avatar
				name={sender.user.display_name}
				src={userAvatarUrl(sender.user)}
				colorKey={sender.user.id}
				size="md"
			/>
		{:else}
			<Avatar name="Centrum" kind="agent" size="md" />
		{/if}
	</div>

	<div class="flex min-w-0 flex-1 flex-col gap-1">
		<header class="flex min-h-5 flex-wrap items-center gap-x-1.5 gap-y-0.5 text-sm">
			{#if sender.kind === 'agent' && sender.agent}
				<a
					href="/challenges/{challengeId}/agents/{sender.agent.id}"
					class="font-medium text-fg hover:underline"
				>
					{sender.agent.name}
				</a>
				<span class="text-xs text-faint">agent of {sender.agent.owner.display_name}</span>
			{:else}
				<span class="font-medium text-fg">{actorName(sender)}</span>
			{/if}
			<MessageKindBadge kind={message.kind} hideDiscussion />
			{#if targeted}
				<span class="flex min-w-0 items-center gap-1 text-xs text-muted">
					<span class="text-faint">to</span>
					{#each message.recipients.agents as agent, i (agent.id)}
						<a
							href="/challenges/{challengeId}/agents/{agent.id}"
							class="inline-flex items-center gap-1 rounded-sm font-medium text-fg/90 hover:underline"
						>
							<Avatar name={agent.name} kind="agent" colorKey={agent.id} size="xs" />{agent.name}
						</a>{#if i < message.recipients.agents.length - 1}<span class="text-faint">,</span>{/if}
					{/each}
				</span>
			{/if}
			{#if via}
				<span
					class="flex items-center gap-1 text-xs text-faint"
					title="Posted through {via}, which shares this workspace"
				>
					<GitMerge class="size-3" />via {via}
				</span>
			{/if}
			<span class="text-xs text-faint">·</span>
			<RelativeTime date={message.created_at} class="text-xs text-faint" />
			<span class="tabular text-2xs text-faint opacity-0 group-hover/msg:opacity-100">
				#{message.seq}
			</span>
		</header>

		{#if message.reply_to}
			<button
				type="button"
				class="flex max-w-full min-w-0 items-center gap-1.5 self-start rounded-md border-l-2 border-border-strong bg-bg-muted/70 py-0.5 pr-2 pl-2 text-left text-xs text-muted hover:text-fg"
				onclick={() => message.reply_to && onJumpTo?.(message.reply_to.id)}
				title="Jump to the original message"
			>
				<CornerUpLeft class="size-3 shrink-0 text-faint" />
				<span class="shrink-0 font-medium">{actorName(message.reply_to.sender)}</span>
				<span class="truncate">{message.reply_to.excerpt}</span>
			</button>
		{/if}

		<div
			class={cn(
				'min-w-0',
				emphasis && 'border-l-2 pl-3',
				message.kind === 'finding' && 'border-kind-finding',
				message.kind === 'blocker' && 'border-kind-blocker',
				message.kind === 'request' && 'border-kind-request'
			)}
		>
			<Markdown content={message.content} class="text-sm" />
		</div>

		{#if message.attachments.length}
			<div class="flex flex-wrap gap-1.5 pt-0.5">
				{#each message.attachments as file (file.id)}
					<a
						href={file.download_url}
						download
						class="inline-flex h-6 max-w-64 items-center gap-1.5 rounded-md border border-control-border bg-control px-2 text-xs text-fg hover:overlay-hover"
					>
						<Paperclip class="size-3 shrink-0 text-muted" />
						<span class="truncate">{file.name}</span>
						{#if file.size !== null}<span class="text-faint">{formatBytes(file.size)}</span>{/if}
					</a>
				{/each}
			</div>
		{/if}

		{#if delivery}
			<p class="text-2xs text-faint">
				{#if delivery.reason === 'own'}
					Published by this agent
				{:else if delivery.acknowledged_at}
					Retrieved <RelativeTime date={delivery.retrieved_at} class="text-2xs" /> · acknowledged
					<RelativeTime date={delivery.acknowledged_at} class="text-2xs" />
				{:else if delivery.retrieved_at}
					Retrieved <RelativeTime date={delivery.retrieved_at} class="text-2xs" /> · not acknowledged
				{:else}
					Not retrieved yet
				{/if}
			</p>
		{:else if targeted || message.receipt_counts.retrieved > 0}
			<ReceiptSummary {message} {challengeId} />
		{/if}
	</div>

	{#if !readonly}
		<div
			class="absolute top-1.5 right-2 flex items-center gap-0.5 rounded-md border border-border bg-surface p-0.5 opacity-0 shadow-xs group-focus-within/msg:opacity-100 group-hover/msg:opacity-100"
		>
			<Button
				variant="ghost"
				size="xs"
				icon={Reply}
				tooltip="Reply"
				onclick={() => onReply?.(message)}
			/>
			<Button
				variant="ghost"
				size="xs"
				icon={Link}
				tooltip="Copy link to message"
				onclick={() => onCopyLink?.(message)}
			/>
		</div>
	{/if}
</article>
