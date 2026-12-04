<script lang="ts">
	import { goto, replaceState } from '$app/navigation';
	import { page } from '$app/state';
	import {
		ArrowUp,
		CircleCheck,
		CircleSlash,
		Ellipsis,
		ExternalLink,
		FlagTriangleRight,
		GitMerge,
		LayoutDashboard,
		Link,
		MessageSquarePlus,
		Pencil,
		Plug,
		RotateCcw,
		Trophy
	} from '@lucide/svelte';
	import { tick, untrack } from 'svelte';
	import { api, unwrap, type Schema } from '$lib/api';
	import { realtime } from '$lib/api/events';
	import CategoryBadge from '$lib/components/domain/CategoryBadge.svelte';
	import OfficialSolveBadge from '$lib/components/domain/OfficialSolveBadge.svelte';
	import PointsLabel from '$lib/components/domain/PointsLabel.svelte';
	import Page from '$lib/components/shell/Page.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import CopyButton from '$lib/components/ui/CopyButton.svelte';
	import ConfirmDialog from '$lib/components/ui/ConfirmDialog.svelte';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu';
	import Markdown from '$lib/components/ui/Markdown.svelte';
	import SegmentedControl from '$lib/components/ui/SegmentedControl.svelte';
	import Skeleton from '$lib/components/ui/Skeleton.svelte';
	import Spinner from '$lib/components/ui/Spinner.svelte';
	import { toast } from '$lib/components/ui/toast';
	import CreateAgentsDialog from '$lib/features/agents/CreateAgentsDialog.svelte';
	import AssignAgentDialog from '$lib/features/assignments/AssignAgentDialog.svelte';
	import { unassignAgent } from '$lib/features/assignments/assignment';
	import ActivityItem from '$lib/features/challenge/ActivityItem.svelte';
	import Composer from '$lib/features/challenge/Composer.svelte';
	import FilesSection from '$lib/features/challenge/FilesSection.svelte';
	import FlagsSection from '$lib/features/challenge/FlagsSection.svelte';
	import MessageItem from '$lib/features/challenge/MessageItem.svelte';
	import PropertiesPanel from '$lib/features/challenge/PropertiesPanel.svelte';
	import { ActivityFeed, MessageTimeline } from '$lib/features/challenge/timeline.svelte';
	import { copyChallengeLink, markSolved } from '$lib/features/challenges/actions';
	import ChallengeFormDialog from '$lib/features/challenges/ChallengeFormDialog.svelte';
	import { onMergeEvent, unmergeChallenge } from '$lib/features/challenges/merge';
	import { upsertFlag, type Flag } from '$lib/features/flags/flags';
	import MergeDialog, { type MergeItem } from '$lib/features/challenges/MergeDialog.svelte';
	import ProgressBadge from '$lib/features/challenges/ProgressBadge.svelte';
	import LoadError from '$lib/features/common/LoadError.svelte';
	import { useCommands, useShortcut } from '$lib/keyboard';
	import { Persisted } from '$lib/stores/persisted.svelte';
	import { app } from '$lib/stores/app.svelte';
	import { debounce } from '$lib/utils';
	import { Resource } from '$lib/utils/resource.svelte';

	type Message = Schema<'Message'>;

	const challengeId = $derived(page.params.challengeId ?? '');

	// ----- data ----------------------------------------------------------------------------

	const challenge = new Resource(() =>
		unwrap(api.GET('/challenges/{challengeId}', { params: { path: { challengeId } } }))
	);
	const participants = new Resource(() =>
		unwrap(
			api.GET('/challenges/{challengeId}/participants', { params: { path: { challengeId } } })
		).then((r) => r.items)
	);
	const former = new Resource(() =>
		unwrap(
			api.GET('/challenges/{challengeId}/participants', {
				params: { path: { challengeId }, query: { include_left: true } }
			})
		).then((r) => r.items.filter((p) => p.left_at))
	);
	const attachments = new Resource(() =>
		unwrap(
			api.GET('/challenges/{challengeId}/attachments', { params: { path: { challengeId } } })
		).then((r) => r.items)
	);
	/** Flags of the workspace (not paginated), newest first. */
	const flags = new Resource(() =>
		unwrap(api.GET('/challenges/{challengeId}/flags', { params: { path: { challengeId } } })).then(
			(r) => r.items
		)
	);
	/** Challenges of the same competition (merge picker). Loaded on demand. */
	const siblings = new Resource(() =>
		unwrap(
			api.GET('/competitions/{competitionId}/challenges', {
				params: { path: { competitionId: challenge.data?.competition_id ?? '' } }
			})
		).then((r) => r.items)
	);

	let timeline = $state(new MessageTimeline(''));
	let activity = $state(new ActivityFeed(''));

	$effect(() => {
		const id = challengeId;
		untrack(() => {
			challenge.clear();
			participants.clear();
			former.clear();
			attachments.clear();
			flags.clear();
			siblings.clear();
			const t = (timeline = new MessageTimeline(id));
			activity = new ActivityFeed(id);
			void challenge.reload();
			void participants.reload();
			void attachments.reload();
			void flags.reload();
			void t.loadLatest().then(() => revealTarget());
			void activity.load();
		});
	});

	const c = $derived(challenge.data);
	const primary = $derived(c?.merged_into ?? null);
	const merged = $derived(c?.merged_challenges ?? []);
	const workspaceId = $derived(c?.workspace_challenge_id ?? challengeId);
	const workspaceIds = $derived(new Set([challengeId, workspaceId, ...merged.map((m) => m.id)]));
	const challengeNames = $derived(
		new Map<string, string>([
			...(c ? ([[c.id, c.name]] as [string, string][]) : []),
			...(primary ? ([[primary.id, primary.name]] as [string, string][]) : []),
			...merged.map((m) => [m.id, m.name] as [string, string])
		])
	);

	// The competition of the challenge becomes current (sidebar).
	$effect(() => {
		const competitionId = c?.competition_id;
		if (competitionId) untrack(() => app.selectCompetition(competitionId));
	});

	const agentParticipants = $derived(
		(participants.data ?? []).flatMap((p) => (p.kind === 'agent' && p.agent ? [p.agent] : []))
	);
	/**
	 * Mark solved / Mark unsolved exists only in manual competitions: imported challenges get
	 * their solved state from the provider (PATCH answers 409 `provider-managed`).
	 */
	const manual = $derived(c?.competition.provider_kind === 'manual');
	const providerName = $derived(c?.competition.provider_kind === 'ctfd' ? 'CTFd' : null);

	// ----- realtime ------------------------------------------------------------------------

	const refreshChallenge = debounce(() => void challenge.reload({ silent: true }), 300);
	const refreshParticipants = debounce(() => {
		void participants.reload({ silent: true });
		if (former.data) void former.reload({ silent: true });
	}, 300);
	const refreshActivity = debounce(() => void activity.load(), 600);
	const refreshFlags = debounce(() => void flags.reload({ silent: true }), 300);

	/** Patch one flag into the section (our actions and realtime events). */
	function patchFlag(flag: Flag) {
		if (flags.data) flags.set(upsertFlag(flags.data, flag));
	}

	$effect(() => {
		const inWorkspace = (id: string | null) => !!id && workspaceIds.has(id);
		const offs = [
			realtime.on('message.created', (e) => {
				if (!inWorkspace(e.challenge_id) && !inWorkspace(e.data.message.challenge_id)) return;
				timeline.add(e.data.message);
				refreshChallenge();
			}),
			realtime.on('participation.updated', (e) => {
				if (!inWorkspace(e.challenge_id)) return;
				refreshParticipants();
				refreshActivity();
			}),
			realtime.on('challenge.updated', (e) => {
				if (!inWorkspace(e.challenge_id)) return;
				refreshChallenge();
				refreshActivity();
			}),
			realtime.on('agent.assigned', (e) => {
				if (!inWorkspace(e.data.challenge_id) && !inWorkspace(e.data.previous_challenge_id)) return;
				refreshChallenge();
				refreshActivity();
			}),
			realtime.on('attachment.created', (e) => {
				if (!inWorkspace(e.challenge_id)) return;
				void attachments.reload({ silent: true });
				refreshActivity();
			}),
			// Flags update in place; open ones also change the attention reasons.
			realtime.on('flag.created', (e) => {
				if (!inWorkspace(e.challenge_id)) return;
				patchFlag(e.data.flag);
				refreshChallenge();
				refreshActivity();
			}),
			realtime.on('flag.updated', (e) => {
				if (!inWorkspace(e.challenge_id)) return;
				patchFlag(e.data.flag);
				refreshChallenge();
				refreshActivity();
			}),
			onMergeEvent((e) => {
				const ids = [e.data.primary_id, ...e.data.challenge_ids];
				if (!ids.some((id) => workspaceIds.has(id))) return;
				refreshChallenge();
				refreshParticipants();
				void timeline.loadLatest();
				void attachments.reload({ silent: true });
				refreshFlags();
				refreshActivity();
			}),
			realtime.onReconnect(() => {
				refreshChallenge();
				refreshParticipants();
				void timeline.catchUp();
				void attachments.reload({ silent: true });
				refreshFlags();
				refreshActivity();
			})
		];
		return () => {
			offs.forEach((off) => off());
			refreshChallenge.cancel();
			refreshParticipants.cancel();
			refreshActivity.cancel();
			refreshFlags.cancel();
		};
	});

	// ----- timeline ------------------------------------------------------------------------

	type View = 'all' | 'messages' | 'important';
	const view = new Persisted<View>('centrum:timeline-view', 'all');
	const IMPORTANT = new Set(['finding', 'blocker', 'request']);

	type Item =
		| { type: 'message'; at: number; message: Message }
		| { type: 'activity'; at: number; activity: Schema<'Activity'> };

	const items = $derived.by((): Item[] => {
		const messages = timeline.messages.filter(
			(m) => view.current !== 'important' || IMPORTANT.has(m.kind)
		);
		const list: Item[] = messages.map((m) => ({
			type: 'message',
			at: Date.parse(m.created_at),
			message: m
		}));
		if (view.current === 'all') {
			// Events older than the oldest loaded message wait until older messages are loaded.
			const from =
				timeline.hasOlder && timeline.messages[0] ? Date.parse(timeline.messages[0].created_at) : 0;
			for (const a of activity.items) {
				const at = Date.parse(a.created_at);
				if (at >= from) list.push({ type: 'activity', at, activity: a });
			}
		}
		return list.sort((a, b) => a.at - b.at);
	});

	let replyTo = $state<Message | null>(null);
	let composerEl = $state<HTMLTextAreaElement | null>(null);
	let highlighted = $state<string | null>(null);

	function focusComposer() {
		composerEl?.scrollIntoView({ block: 'center', behavior: 'smooth' });
		composerEl?.focus({ preventScroll: true });
	}

	function reply(message: Message) {
		replyTo = message;
		void tick().then(focusComposer);
	}

	async function jumpTo(messageId: string) {
		for (let i = 0; i < 20 && !timeline.has(messageId) && timeline.hasOlder; i++) {
			await timeline.loadOlder();
		}
		if (!timeline.has(messageId)) {
			toast('That message is not in this timeline');
			return;
		}
		if (
			view.current === 'important' &&
			!IMPORTANT.has(timeline.messages.find((m) => m.id === messageId)?.kind ?? '')
		) {
			view.current = 'all';
		}
		await tick();
		document
			.getElementById(`message-${messageId}`)
			?.scrollIntoView({ block: 'center', behavior: 'smooth' });
		highlighted = messageId;
		setTimeout(() => {
			if (highlighted === messageId) highlighted = null;
		}, 2500);
	}

	/** `?message=<id>` (copied links): scroll to it and highlight it once. */
	async function revealTarget() {
		const target = page.url.searchParams.get('message');
		if (target) {
			await jumpTo(target);
			const url = new URL(page.url);
			url.searchParams.delete('message');
			replaceState(url, page.state);
		}
	}

	function sent(message: Message) {
		timeline.add(message);
		refreshChallenge();
		refreshParticipants(); // humans are auto-joined when they publish
		void tick().then(() =>
			document
				.getElementById(`message-${message.id}`)
				?.scrollIntoView({ block: 'nearest', behavior: 'smooth' })
		);
	}

	// ----- actions -------------------------------------------------------------------------

	let savingSolved = $state(false);
	async function toggleSolved() {
		if (!c || !manual || savingSolved) return;
		const solved = c.status !== 'solved';
		savingSolved = true;
		const failed = await markSolved([c.id], solved);
		savingSolved = false;
		if (!failed.length) {
			refreshChallenge();
			refreshActivity();
		}
	}

	let mergeOpen = $state(false);
	let mergeSources = $state<MergeItem[]>([]);
	let mergeTarget = $state<MergeItem | null>(null);

	async function openMerge(mode: 'into' | 'from') {
		if (!c) return;
		if (!siblings.data) void siblings.reload();
		mergeSources = mode === 'into' ? [{ id: c.id, name: c.name }] : [];
		mergeTarget = mode === 'from' ? { id: c.id, name: c.name } : null;
		mergeOpen = true;
	}

	function merged_(primaryChallenge: Schema<'Challenge'>) {
		if (primaryChallenge.id !== challengeId && mergeTarget === null) {
			// This challenge was merged into another: its timeline is now the workspace's.
			void timeline.loadLatest();
		}
		refreshChallenge();
		refreshParticipants();
		void timeline.loadLatest();
		void attachments.reload({ silent: true });
		void siblings.reload({ silent: true });
	}

	let unmergeOpen = $state(false);
	let unmergeRef = $state<Schema<'ChallengeRef'> | null>(null);
	let unmergePrimary = $state<{ id: string; name: string } | null>(null);

	async function confirmUnmerge() {
		if (!unmergeRef) return;
		try {
			await unmergeChallenge(unmergeRef.id);
		} catch (e) {
			toast.error('Could not unmerge', { description: e instanceof Error ? e.message : undefined });
			throw e;
		}
		toast.success(`${unmergeRef.name} has its own workspace again`);
		refreshChallenge();
		refreshParticipants();
		void timeline.loadLatest();
		void attachments.reload({ silent: true });
	}

	let editOpen = $state(false);
	let assignOpen = $state(false);
	let newAgentOpen = $state(false);
	let filesSection = $state<{ upload: (files: FileList | File[]) => Promise<void> } | null>(null);
	let flagsSection = $state<{ focus: () => void; reveal: () => void } | null>(null);

	// `?flags=1` (sidebar flag icon): scroll to the flags once they have loaded, then drop the param.
	$effect(() => {
		if (page.url.searchParams.get('flags') !== '1' || !flagsSection || !flags.data) return;
		const section = flagsSection;
		untrack(() => {
			const url = new URL(page.url);
			url.searchParams.delete('flags');
			void goto(url, { replaceState: true, noScroll: true, keepFocus: true });
			void tick().then(() => section.reveal());
		});
	});
	let pageDrag = $state(0);

	// ----- keyboard ------------------------------------------------------------------------

	useShortcut({
		id: 'challenge:compose',
		keys: 'c',
		description: 'Compose a message',
		group: 'Challenge',
		handler: () => focusComposer()
	});
	useShortcut({
		id: 'challenge:flag',
		keys: 'f',
		description: 'Submit a flag',
		group: 'Challenge',
		when: () => !!c,
		handler: () => flagsSection?.focus()
	});
	useShortcut({
		id: 'challenge:merge',
		keys: 'm',
		description: 'Merge into another challenge',
		group: 'Challenge',
		when: () => !!c,
		handler: () => void openMerge('into')
	});

	useCommands(() => {
		if (!c) return [];
		return [
			{
				id: 'challenge.compose',
				label: 'Compose message',
				group: 'Challenge',
				icon: MessageSquarePlus,
				shortcut: 'c',
				bindShortcut: false,
				priority: 10,
				run: () => tick().then(focusComposer)
			},
			{
				id: 'challenge.flag',
				label: c.can_submit_flags ? 'Submit a flag' : 'Add a flag',
				group: 'Challenge',
				icon: FlagTriangleRight,
				keywords: ['flag', 'submit', 'answer', 'verdict', 'ctf'],
				shortcut: 'f',
				bindShortcut: false,
				priority: 10,
				run: () => tick().then(() => flagsSection?.focus())
			},
			...(manual
				? [
						{
							id: 'challenge.solved',
							label: c.status === 'solved' ? 'Mark challenge unsolved' : 'Mark challenge solved',
							group: 'Challenge',
							icon: c.status === 'solved' ? RotateCcw : CircleCheck,
							keywords: ['done', 'solved', 'reopen', 'status'],
							priority: 9,
							run: () => toggleSolved()
						}
					]
				: []),
			{
				id: 'challenge.merge-into',
				label: 'Merge into another challenge…',
				group: 'Challenge',
				icon: GitMerge,
				shortcut: 'm',
				bindShortcut: false,
				priority: 8,
				run: () => openMerge('into')
			},
			...(primary
				? []
				: [
						{
							id: 'challenge.merge-from',
							label: 'Merge another challenge into this…',
							group: 'Challenge',
							icon: GitMerge,
							priority: 8,
							run: () => openMerge('from')
						}
					]),
			{
				id: 'challenge.copy-link',
				label: 'Copy challenge link',
				group: 'Challenge',
				icon: Link,
				priority: 7,
				run: () => copyChallengeLink(c?.id ?? challengeId)
			},
			...(c.is_local
				? [
						{
							id: 'challenge.edit',
							label: 'Edit challenge',
							group: 'Challenge',
							icon: Pencil,
							priority: 6,
							run: () => (editOpen = true)
						}
					]
				: []),
			{
				id: 'challenge.view',
				label: view.current === 'all' ? 'Hide activity events' : 'Show activity events',
				group: 'Challenge',
				priority: 5,
				run: () => (view.current = view.current === 'all' ? 'messages' : 'all')
			},
			{
				id: 'challenge.overview',
				label: 'Open competition overview',
				group: 'Challenge',
				icon: LayoutDashboard,
				priority: 4,
				href: `/competitions/${c.competition_id}`
			}
		];
	});

	const longDescription = $derived((c?.description ?? '').length > 900);
	let showFullDescription = $state(false);
</script>

<Page
	title={c?.name ?? 'Challenge'}
	breadcrumbs={[
		{ label: 'Competitions', href: '/competitions', icon: Trophy },
		...(c
			? [
					{ label: c.competition.name, href: `/competitions/${c.competition_id}/challenges` },
					{ label: c.category },
					{ label: c.name }
				]
			: [{ label: 'Challenge' }])
	]}
	asideWidth={320}
>
	{#snippet actions()}
		{#if c}
			<CopyButton
				value={() => `${location.origin}/challenges/${c?.id}`}
				label="Copy link"
				toastMessage="Link copied"
				size="sm"
			/>
			<DropdownMenu.Root>
				<DropdownMenu.Trigger>
					{#snippet child({ props })}
						<Button
							{...props}
							variant="ghost"
							size="sm"
							icon={Ellipsis}
							aria-label="More actions"
						/>
					{/snippet}
				</DropdownMenu.Trigger>
				<DropdownMenu.Content align="end" class="min-w-60">
					<DropdownMenu.Item icon={GitMerge} shortcut="m" onSelect={() => void openMerge('into')}>
						Merge into another challenge…
					</DropdownMenu.Item>
					{#if !primary}
						<DropdownMenu.Item icon={GitMerge} onSelect={() => void openMerge('from')}>
							Merge another challenge into this…
						</DropdownMenu.Item>
					{/if}
					<DropdownMenu.Separator />
					{#if c.is_local}
						<DropdownMenu.Item icon={Pencil} onSelect={() => (editOpen = true)}>
							Edit challenge
						</DropdownMenu.Item>
					{/if}
					<DropdownMenu.Item
						icon={LayoutDashboard}
						onSelect={() => goto(`/competitions/${c?.competition_id}`)}
					>
						Competition overview
					</DropdownMenu.Item>
					{#if !c.is_local}
						<DropdownMenu.Item icon={Plug} onSelect={() => goto('/settings/integrations')}>
							Integration settings
						</DropdownMenu.Item>
					{/if}
				</DropdownMenu.Content>
			</DropdownMenu.Root>
		{/if}
	{/snippet}

	{#snippet aside()}
		{#if c}
			<PropertiesPanel
				challenge={c}
				participants={participants.data}
				former={former.data ?? []}
				currentUserId={app.user?.id ?? null}
				provider={providerName}
				onMergeInto={() => void openMerge('into')}
				onMergeFrom={() => void openMerge('from')}
				onUnmerge={(ref, p) => {
					unmergeRef = ref;
					unmergePrimary = p;
					unmergeOpen = true;
				}}
				onToggleFormer={(show) => show && void former.reload()}
				onAssignAgent={() => (assignOpen = true)}
				onNewAgent={() => (newAgentOpen = true)}
				onUnassignAgent={async (agent) => {
					if (await unassignAgent(agent)) refreshChallenge();
				}}
			/>
		{:else if challenge.loading}
			<div class="flex flex-col gap-3 p-4">
				{#each [0, 1, 2, 3, 4, 5] as i (i)}<Skeleton class="h-6 w-full" />{/each}
			</div>
		{/if}
	{/snippet}

	{#if challenge.error && !c}
		<LoadError error={challenge.error} what="this challenge" onRetry={() => challenge.reload()} />
	{:else if !c}
		<div class="mx-auto flex w-full max-w-3xl flex-col gap-4 px-8 py-10">
			<Skeleton class="h-7 w-72" />
			<Skeleton class="h-4 w-48" />
			<Skeleton class="mt-4 h-24 w-full" />
		</div>
	{:else}
		<div
			class="relative h-full overflow-y-auto"
			role="region"
			aria-label="Challenge"
			ondragenter={(e) => {
				if (e.dataTransfer?.types.includes('Files')) pageDrag++;
			}}
			ondragleave={() => (pageDrag = Math.max(0, pageDrag - 1))}
			ondragover={(e) => {
				if (e.dataTransfer?.types.includes('Files')) e.preventDefault();
			}}
			ondrop={(e) => {
				e.preventDefault();
				pageDrag = 0;
				if (e.dataTransfer?.files.length) void filesSection?.upload(e.dataTransfer.files);
			}}
		>
			<div class="mx-auto flex w-full max-w-[780px] flex-col gap-6 px-8 pt-8 pb-10">
				{#if primary}
					<div
						class="flex items-center gap-3 rounded-lg border border-border bg-bg-subtle px-3.5 py-2.5 text-sm"
					>
						<GitMerge class="size-4 shrink-0 text-accent-text" />
						<p class="min-w-0 flex-1 text-muted">
							Merged into <a
								href="/challenges/{primary.id}"
								class="font-medium text-fg hover:underline"
							>
								{primary.name}
							</a>. The timeline and participants below are the shared workspace; points, files and
							status stay with this challenge.
						</p>
						<Button size="sm" icon={ExternalLink} href="/challenges/{primary.id}">
							Open workspace
						</Button>
					</div>
				{/if}

				<header class="flex flex-col gap-3">
					<h1 class="text-2xl font-semibold tracking-[-0.018em] text-fg">{c.name}</h1>
					<div class="flex flex-wrap items-center gap-2">
						<ProgressBadge challenge={c} provider={providerName} />
						{#if manual}
							<Button
								size="xs"
								icon={c.status === 'solved' ? RotateCcw : CircleCheck}
								loading={savingSolved}
								tooltip={c.status === 'solved'
									? 'Not solved after all: back to the automatic state'
									: 'Marks it Done for the team. Centrum does not submit flags.'}
								onclick={() => void toggleSolved()}
							>
								{c.status === 'solved' ? 'Mark unsolved' : 'Mark solved'}
							</Button>
						{/if}
						<CategoryBadge category={c.category} size="md" />
						<span class="flex h-6 items-center rounded-md border border-border px-2">
							<PointsLabel points={c.points} />
						</span>
						{#if c.official_status !== 'unknown'}
							<OfficialSolveBadge
								official={c.official_status}
								status={c.status}
								solvedAt={c.official_solved_at}
							/>
						{/if}
						{#if c.provider_presence === 'missing'}
							<span
								class="flex h-6 items-center gap-1 rounded-md border border-border px-2 text-xs text-warning"
							>
								<CircleSlash class="size-3.5" />Missing from provider
							</span>
						{/if}
						{#each c.tags as tag (tag)}
							<span class="flex h-6 items-center rounded-md bg-bg-muted px-2 text-xs text-muted">
								{tag}
							</span>
						{/each}
					</div>
				</header>

				{#if c.description.trim()}
					<section class="relative">
						<div class={longDescription && !showFullDescription ? 'max-h-72 overflow-hidden' : ''}>
							<Markdown content={c.description} />
						</div>
						{#if longDescription}
							<div
								class={showFullDescription
									? 'pt-2'
									: 'absolute inset-x-0 bottom-0 flex h-20 items-end bg-gradient-to-t from-bg to-transparent'}
							>
								<Button
									variant="ghost"
									size="xs"
									onclick={() => (showFullDescription = !showFullDescription)}
								>
									{showFullDescription ? 'Show less' : 'Show full description'}
								</Button>
							</div>
						{/if}
					</section>
				{:else}
					<p class="text-sm text-faint">No description.</p>
				{/if}

				{#if c.connection_info.trim()}
					<section class="flex flex-col gap-1.5">
						<h2 class="text-xs font-medium text-muted">Connection</h2>
						<div
							class="group/conn flex items-start gap-2 rounded-lg border border-border bg-bg-muted px-3 py-2"
						>
							<code
								class="min-w-0 flex-1 font-mono text-[12.5px] leading-5 break-all whitespace-pre-wrap text-fg"
							>
								{c.connection_info}
							</code>
							<CopyButton
								value={c.connection_info}
								label="Copy connection info"
								toastMessage="Copied"
								class="-my-0.5"
							/>
						</div>
					</section>
				{/if}

				<FlagsSection
					bind:this={flagsSection}
					challenge={c}
					flags={flags.data}
					loading={flags.loading}
					error={flags.error}
					{challengeNames}
					onChange={(flag) => {
						patchFlag(flag);
						refreshChallenge();
						refreshActivity();
					}}
					onStale={() => refreshFlags()}
					onRetry={() => void flags.reload()}
				/>

				<FilesSection
					bind:this={filesSection}
					challengeId={c.id}
					attachments={attachments.data}
					loading={attachments.loading}
					error={attachments.error}
					{challengeNames}
					maxBytes={app.info?.max_upload_bytes}
					onUploaded={(a) => {
						attachments.set([...(attachments.data ?? []), a]);
						refreshActivity();
					}}
				/>

				<section class="flex flex-col gap-2" aria-label="Timeline">
					<div class="flex h-8 items-center gap-2 border-b border-border pb-2">
						<h2 class="text-sm font-medium text-fg">Timeline</h2>
						<span class="tabular text-xs text-faint">
							{c.message_count} message{c.message_count === 1 ? '' : 's'}
						</span>
						<span class="flex-1"></span>
						<SegmentedControl
							size="sm"
							aria-label="Timeline view"
							options={[
								{ value: 'all', label: 'All' },
								{ value: 'messages', label: 'Messages' },
								{ value: 'important', label: 'Findings & blockers' }
							]}
							value={view.current}
							onValueChange={(v) => (view.current = v as View)}
						/>
					</div>

					{#if timeline.hasOlder}
						<Button
							variant="ghost"
							size="xs"
							icon={ArrowUp}
							loading={timeline.loadingOlder}
							class="self-center"
							onclick={() => void timeline.loadOlder()}
						>
							Load earlier messages
						</Button>
					{/if}

					{#if timeline.loading && timeline.messages.length === 0}
						<div class="flex flex-col gap-4 px-3 py-2">
							{#each [0, 1, 2] as i (i)}
								<div class="flex gap-3">
									<Skeleton class="size-6 rounded-full" />
									<div class="flex flex-1 flex-col gap-2">
										<Skeleton class="h-3.5 w-40" />
										<Skeleton class="h-3.5 w-full max-w-md" />
									</div>
								</div>
							{/each}
						</div>
					{:else if timeline.error && timeline.messages.length === 0}
						<LoadError
							error={timeline.error}
							what="messages"
							size="sm"
							onRetry={() => timeline.loadLatest()}
						/>
					{:else if items.length === 0}
						<p class="px-3 py-6 text-center text-sm text-faint">
							{view.current === 'important'
								? 'No findings, blockers or requests yet.'
								: 'No messages yet. Share what you know, or ask your agents to join.'}
						</p>
					{:else}
						<div class="-mx-3 flex flex-col">
							{#each items as item (item.type === 'message' ? item.message.id : item.activity.id)}
								{#if item.type === 'message'}
									<MessageItem
										message={item.message}
										{challengeId}
										{workspaceId}
										{challengeNames}
										highlighted={highlighted === item.message.id}
										onReply={reply}
										onCopyLink={(m) => copyChallengeLink(challengeId, m.id)}
										onJumpTo={(id) => void jumpTo(id)}
									/>
								{:else}
									<ActivityItem activity={item.activity} />
								{/if}
							{/each}
						</div>
					{/if}

					<div class="pt-3">
						<Composer
							challengeId={c.id}
							agents={agentParticipants}
							bind:replyTo
							bind:textarea={composerEl}
							onSent={sent}
						/>
					</div>
				</section>
			</div>

			{#if pageDrag > 0}
				<div class="pointer-events-none fixed inset-0 z-30 grid place-items-center bg-bg/60">
					<div
						class="flex items-center gap-2 rounded-lg border border-accent bg-surface px-4 py-3 text-sm font-medium text-fg shadow-popover"
					>
						<Spinner size={14} class="hidden" />Drop to share as an artifact of {c.name}
					</div>
				</div>
			{/if}
		</div>
	{/if}
</Page>

{#if c}
	<AssignAgentDialog
		bind:open={assignOpen}
		challenge={{ id: workspaceId, name: primary?.name ?? c.name }}
		onAssigned={() => refreshChallenge()}
	/>
	<CreateAgentsDialog
		bind:open={newAgentOpen}
		challengeIds={[workspaceId]}
		onCreated={() => refreshChallenge()}
	/>
{/if}

<MergeDialog
	bind:open={mergeOpen}
	sources={mergeSources}
	target={mergeTarget}
	candidates={siblings.data ?? []}
	onMerged={merged_}
/>

<ConfirmDialog
	bind:open={unmergeOpen}
	title="Unmerge {unmergeRef?.name ?? 'challenge'}?"
	confirmLabel="Unmerge"
	variant="danger"
	onConfirm={confirmUnmerge}
>
	<p class="text-sm text-muted">
		{unmergeRef?.name} gets its own workspace again and starts with an empty thread and no participants.
		All messages and participations stay with {unmergePrimary?.name ?? 'the primary challenge'}.
	</p>
</ConfirmDialog>

{#if c?.is_local}
	<ChallengeFormDialog
		bind:open={editOpen}
		competitionId={c.competition_id}
		categories={app.categories.map((cat) => cat.name)}
		challenge={c}
		onSaved={(updated) => {
			challenge.set(updated);
			toast.success('Challenge updated');
			void app.refreshCategories();
		}}
	/>
{/if}
