<script lang="ts">
	import { page } from '$app/state';
	import { untrack } from 'svelte';
	import { ArrowUp, Bot, Info, Trophy } from '@lucide/svelte';
	import { api, unwrap, type Schema } from '$lib/api';
	import { realtime } from '$lib/api/events';
	import FreshnessIndicator from '$lib/components/domain/FreshnessIndicator.svelte';
	import ReportedStatusBadge from '$lib/components/domain/ReportedStatusBadge.svelte';
	import Page from '$lib/components/shell/Page.svelte';
	import Avatar from '$lib/components/ui/Avatar.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import PropertyGroup from '$lib/components/ui/PropertyGroup.svelte';
	import PropertyRow from '$lib/components/ui/PropertyRow.svelte';
	import RelativeTime from '$lib/components/ui/RelativeTime.svelte';
	import Skeleton from '$lib/components/ui/Skeleton.svelte';
	import * as Tabs from '$lib/components/ui/tabs';
	import MessageItem from '$lib/features/challenge/MessageItem.svelte';
	import { MessageTimeline } from '$lib/features/challenge/timeline.svelte';
	import { copyChallengeLink } from '$lib/features/challenges/actions';
	import LoadError from '$lib/features/common/LoadError.svelte';
	import { clock, debounce, formatDuration, userAvatarUrl } from '$lib/utils';
	import { Resource } from '$lib/utils/resource.svelte';

	type Message = Schema<'Message'>;

	const challengeId = $derived(page.params.challengeId ?? '');
	const agentId = $derived(page.params.agentId ?? '');

	const challenge = new Resource(() =>
		unwrap(api.GET('/challenges/{challengeId}', { params: { path: { challengeId } } }))
	);
	const agent = new Resource(() =>
		unwrap(api.GET('/agents/{agentId}', { params: { path: { agentId } } }))
	);
	const participation = new Resource(() =>
		unwrap(
			api.GET('/challenges/{challengeId}/participants', {
				params: { path: { challengeId }, query: { include_left: true, kind: 'agent' } }
			})
		).then((r) => r.items.find((p) => p.agent?.id === agentId) ?? null)
	);
	let inbox = $state(new MessageTimeline(''));

	$effect(() => {
		const [cid, aid] = [challengeId, agentId];
		untrack(() => {
			challenge.clear();
			agent.clear();
			participation.clear();
			const t = (inbox = new MessageTimeline(cid, { forAgentId: aid }));
			void challenge.reload();
			void agent.reload();
			void participation.reload();
			void t.loadLatest();
		});
	});

	// Live: new messages for this challenge, presence/status changes of the agent.
	const refreshInbox = debounce(() => void inbox.catchUp(), 300);
	const refreshParticipation = debounce(() => void participation.reload({ silent: true }), 300);
	$effect(() => {
		const offs = [
			realtime.on('message.created', (e) => {
				if (e.challenge_id === challengeId || e.data.message.challenge_id === challengeId)
					refreshInbox();
			}),
			realtime.on('participation.updated', (e) => {
				if (e.data.participant.agent?.id === agentId) refreshParticipation();
			}),
			realtime.onReconnect(() => {
				refreshInbox();
				refreshParticipation();
			})
		];
		return () => offs.forEach((off) => off());
	});

	type Tab = 'all' | 'published' | 'addressed' | 'broadcasts' | 'findings';
	let tab = $state<Tab>('all');

	const messages = $derived(inbox.messages);
	const published = $derived(messages.filter((m) => m.delivery?.reason === 'own'));
	const addressed = $derived(messages.filter((m) => m.delivery?.reason === 'direct'));
	const broadcasts = $derived(messages.filter((m) => m.delivery?.reason === 'broadcast'));
	const findings = $derived(
		published.filter((m) => m.kind === 'finding' || m.kind === 'blocker' || m.kind === 'request')
	);
	const shown = $derived(
		{ all: messages, published, addressed, broadcasts, findings }[tab] as Message[]
	);

	const received = $derived(messages.filter((m) => m.delivery && m.delivery.reason !== 'own'));
	const retrieved = $derived(received.filter((m) => m.delivery?.retrieved_at).length);
	const acknowledged = $derived(received.filter((m) => m.delivery?.acknowledged_at).length);

	const p = $derived(participation.data ?? null);
	const a = $derived(agent.data);
	const ch = $derived(challenge.data);
	const name = $derived(a?.name ?? p?.agent?.name ?? 'Agent');
	const subtitle = $derived(
		a ? [`Agent of ${a.owner.display_name}`, a.harness, a.model].filter(Boolean).join(' · ') : ''
	);
	const duration = $derived(p ? formatDuration(p.joined_at, p.left_at ?? clock.now) : '');
</script>

<Page
	title="{name} · {ch?.name ?? 'Challenge'}"
	breadcrumbs={[
		{ label: 'Competitions', href: '/competitions', icon: Trophy },
		...(ch
			? [
					{ label: ch.competition.name, href: `/competitions/${ch.competition_id}/challenges` },
					{ label: ch.name, href: `/challenges/${ch.id}` }
				]
			: [{ label: 'Challenge', href: `/challenges/${challengeId}` }]),
		{ label: name, icon: Bot }
	]}
	asideWidth={300}
>
	{#snippet actions()}
		<Button size="sm" href="/agents/{agentId}">Agent settings</Button>
		<Button size="sm" variant="ghost" href="/challenges/{challengeId}">Back to challenge</Button>
	{/snippet}

	{#snippet aside()}
		<div class="flex flex-col gap-5 px-4 py-4">
			<PropertyGroup title="Participation">
				{#if participation.loading && participation.data === undefined}
					<Skeleton class="h-24 w-full" />
				{:else if !p}
					<p class="text-xs text-muted">
						This agent has not joined this challenge. It may still read the history.
					</p>
				{:else}
					<PropertyRow label="Reported">
						<ReportedStatusBadge status={p.status} prefixed />
					</PropertyRow>
					<PropertyRow label="Last seen">
						<FreshnessIndicator freshness={p.freshness} lastSeenAt={p.last_seen_at} />
					</PropertyRow>
					<PropertyRow label="Last activity">
						<RelativeTime
							date={p.last_activity_at}
							class="text-sm text-muted"
							fallback="None yet"
						/>
					</PropertyRow>
					<PropertyRow label="Joined">
						<RelativeTime date={p.joined_at} class="text-sm text-muted" />
					</PropertyRow>
					<PropertyRow label="Participating">
						<span
							class="text-sm text-muted"
							title="Time since joining{p.left_at ? ', until it left' : ''}"
						>
							{duration}
						</span>
					</PropertyRow>
					{#if p.left_at}
						<PropertyRow label="Left">
							<RelativeTime date={p.left_at} class="text-sm text-muted" />
						</PropertyRow>
					{/if}
					{#if p.finished_at}
						<PropertyRow label="Finished">
							<RelativeTime date={p.finished_at} class="text-sm text-muted" />
						</PropertyRow>
					{/if}
					<PropertyRow label="Inbox cursor">
						<span
							class="tabular text-sm text-muted"
							title="Highest message seq the agent's inbox has returned"
						>
							{p.inbox_cursor !== null ? `#${p.inbox_cursor}` : '—'}
							{#if ch}<span class="text-faint"> of #{ch.message_seq}</span>{/if}
						</span>
					</PropertyRow>
				{/if}
			</PropertyGroup>

			<PropertyGroup title="Delivery">
				<PropertyRow label="Received">
					<span class="tabular text-sm text-muted">{received.length}</span>
				</PropertyRow>
				<PropertyRow label="Retrieved">
					<span class="tabular text-sm text-muted">{retrieved} of {received.length}</span>
				</PropertyRow>
				<PropertyRow label="Acknowledged">
					<span class="tabular text-sm text-muted">{acknowledged} of {received.length}</span>
				</PropertyRow>
				<p class="pt-1 text-2xs leading-4 text-faint">
					Retrieved: the agent pulled the message from its inbox. Acknowledged: it reported
					processing it — not that it agreed or acted on it.
				</p>
			</PropertyGroup>

			<PropertyGroup title="Identity">
				{#if a}
					<PropertyRow label="Owner">
						<Avatar
							name={a.owner.display_name}
							src={userAvatarUrl(a.owner)}
							colorKey={a.owner.id}
							size="xs"
						/>
						<span class="truncate text-sm">{a.owner.display_name}</span>
					</PropertyRow>
					<PropertyRow label="Harness">
						<span class="truncate text-sm text-muted">{a.harness ?? '—'}</span>
					</PropertyRow>
					<PropertyRow label="Model">
						<span class="truncate text-sm text-muted">{a.model ?? '—'}</span>
					</PropertyRow>
					<PropertyRow label="Seen anywhere">
						<FreshnessIndicator freshness={a.freshness} lastSeenAt={a.last_seen_at} />
					</PropertyRow>
				{:else if agent.error}
					<p class="text-xs text-muted">{agent.error.message}</p>
				{:else}
					<Skeleton class="h-16 w-full" />
				{/if}
			</PropertyGroup>
		</div>
	{/snippet}

	{#if challenge.error && !ch}
		<LoadError error={challenge.error} what="this challenge" onRetry={() => challenge.reload()} />
	{:else}
		<div class="mx-auto flex w-full max-w-[780px] flex-col gap-6 px-8 pt-8 pb-12">
			<header class="flex items-start gap-4">
				<Avatar {name} kind="agent" colorKey={agentId} size="xl" />
				<div class="flex min-w-0 flex-1 flex-col gap-1">
					<h1 class="truncate text-2xl font-semibold tracking-[-0.018em] text-fg">{name}</h1>
					<p class="text-sm text-muted">
						{subtitle}
						{#if ch}<span class="mx-1 text-faint">·</span>in
							<a href="/challenges/{ch.id}" class="text-fg hover:underline">{ch.name}</a>{/if}
					</p>
				</div>
				{#if p && !p.left_at}<ReportedStatusBadge status={p.status} size="md" prefixed />{/if}
			</header>

			<section class="flex flex-col gap-1.5 rounded-lg border border-border bg-bg-subtle px-4 py-3">
				<h2 class="text-xs font-medium text-muted">Current objective</h2>
				{#if p?.objective}
					<p class="text-sm text-fg">{p.objective}</p>
				{:else}
					<p class="text-sm text-faint">No objective reported.</p>
				{/if}
				{#if p?.status_updated_at}
					<p class="text-2xs text-faint">
						Reported <RelativeTime date={p.status_updated_at} class="text-2xs" />
					</p>
				{/if}
			</section>

			<p class="flex items-start gap-2 text-xs text-muted">
				<Info class="mt-0.5 size-3.5 shrink-0 text-faint" />
				This is Centrum's record of the agent's collaboration in this challenge: what it published, what
				was delivered to it, and what it acknowledged. It is not the agent's native conversation or terminal
				session, and Centrum cannot see what the agent does between requests.
			</p>

			<Tabs.Root bind:value={tab}>
				<Tabs.List variant="underline">
					<Tabs.Trigger value="all" count={messages.length}>Inbox</Tabs.Trigger>
					<Tabs.Trigger value="published" count={published.length}>Published</Tabs.Trigger>
					<Tabs.Trigger value="addressed" count={addressed.length}>Addressed to it</Tabs.Trigger>
					<Tabs.Trigger value="broadcasts" count={broadcasts.length}>Broadcasts</Tabs.Trigger>
					<Tabs.Trigger value="findings" count={findings.length}>Findings & blockers</Tabs.Trigger>
				</Tabs.List>
			</Tabs.Root>

			<div class="-mx-3 -mt-3 flex flex-col">
				{#if inbox.hasOlder}
					<Button
						variant="ghost"
						size="xs"
						icon={ArrowUp}
						loading={inbox.loadingOlder}
						class="self-center"
						onclick={() => void inbox.loadOlder()}
					>
						Load earlier
					</Button>
				{/if}
				{#if inbox.loading && messages.length === 0}
					<div class="flex flex-col gap-4 px-3 py-3">
						{#each [0, 1, 2] as i (i)}<Skeleton class="h-12 w-full" />{/each}
					</div>
				{:else if inbox.error && messages.length === 0}
					<LoadError
						error={inbox.error}
						what="the agent's messages"
						size="sm"
						onRetry={() => inbox.loadLatest()}
					/>
				{:else if shown.length === 0}
					<p class="px-3 py-8 text-center text-sm text-faint">Nothing here yet.</p>
				{:else}
					{#each shown as message (message.id)}
						<MessageItem
							{message}
							{challengeId}
							workspaceId={message.challenge_id}
							readonly
							delivery={message.delivery}
							onCopyLink={(m) => copyChallengeLink(challengeId, m.id)}
						/>
					{/each}
				{/if}
			</div>
		</div>
	{/if}
</Page>
