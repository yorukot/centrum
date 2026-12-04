<script lang="ts">
	import { KeyRound } from '@lucide/svelte';
	import Badge from '$lib/components/ui/Badge.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import RelativeTime from '$lib/components/ui/RelativeTime.svelte';
	import { clock, cn } from '$lib/utils';
	import { tokenState, type AgentToken } from './agents';

	/** One agent token: name, prefix, provenance, last use, expiry, state, revoke action. */
	interface Props {
		token: AgentToken;
		/** Show the revoke button (owner or admin, token active). */
		canRevoke?: boolean;
		onRevoke?: (token: AgentToken) => void;
		class?: string;
	}

	let { token, canRevoke = false, onRevoke, class: className }: Props = $props();

	const state = $derived(tokenState(token, clock.now));
</script>

<div class="@container">
	<div
		class={cn(
			'group/token flex h-row min-w-0 items-center gap-3 px-4 text-sm',
			state !== 'active' && 'text-muted',
			className
		)}
		title={token.created_by ? `Created by ${token.created_by.display_name}` : undefined}
	>
		<KeyRound class={cn('size-4 shrink-0', state === 'active' ? 'text-muted' : 'text-faint')} />
		<span
			class={cn(
				'max-w-48 shrink-0 truncate',
				state === 'active' ? 'text-fg' : 'text-muted line-through decoration-faint'
			)}
		>
			{token.name || 'Unnamed token'}
		</span>
		<code class="min-w-0 truncate font-mono text-xs text-faint">{token.token_prefix}…</code>
		{#if state === 'revoked'}
			<Badge tone="neutral">Revoked <RelativeTime date={token.revoked_at} tooltip={false} /></Badge>
		{:else if state === 'expired'}
			<Badge tone="warning">Expired</Badge>
		{/if}
		<span class="flex-1"></span>
		<span class="hidden w-28 shrink-0 truncate text-xs text-faint @2xl:block">
			<RelativeTime date={token.created_at} prefix="created" tooltip={false} />
		</span>
		<span
			class="hidden w-24 shrink-0 truncate text-xs @lg:block {token.last_used_at
				? 'text-muted'
				: 'text-faint'}"
		>
			{#if token.last_used_at}
				<RelativeTime date={token.last_used_at} prefix="used" />
			{:else}
				never used
			{/if}
		</span>
		<span class="w-24 shrink-0 truncate text-right text-xs text-faint">
			{#if state === 'active' && token.expires_at}
				<RelativeTime date={token.expires_at} prefix="expires" />
			{:else if state === 'active'}
				no expiry
			{/if}
		</span>
		<span class="flex w-14 shrink-0 justify-end">
			{#if canRevoke && state === 'active'}
				<Button
					variant="ghost"
					size="xs"
					class="text-muted hover:text-danger"
					onclick={() => onRevoke?.(token)}
				>
					Revoke
				</Button>
			{/if}
		</span>
	</div>
</div>
