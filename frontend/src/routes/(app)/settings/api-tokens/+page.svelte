<script lang="ts">
	import { untrack } from 'svelte';
	import { ArrowUpRight, Bot, KeyRound, Plus } from '@lucide/svelte';
	import { api, notifyError, unwrap } from '$lib/api';
	import FreshnessIndicator from '$lib/components/domain/FreshnessIndicator.svelte';
	import SettingsPage from '$lib/components/shell/SettingsPage.svelte';
	import Avatar from '$lib/components/ui/Avatar.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import ConfirmDialog from '$lib/components/ui/ConfirmDialog.svelte';
	import EmptyState from '$lib/components/ui/EmptyState.svelte';
	import SkeletonList from '$lib/components/ui/SkeletonList.svelte';
	import Switch from '$lib/components/ui/Switch.svelte';
	import { toast } from '$lib/components/ui/toast';
	import LoadError from '$lib/features/common/LoadError.svelte';
	import CreateTokenDialog from '$lib/features/agents/CreateTokenDialog.svelte';
	import TokenCreatedDialog from '$lib/features/agents/TokenCreatedDialog.svelte';
	import TokenRow from '$lib/features/agents/TokenRow.svelte';
	import {
		canManageAgent,
		harnessModel,
		isOwnAgent,
		tokenState,
		type Agent,
		type AgentToken,
		type AgentTokenCreated
	} from '$lib/features/agents/agents';
	import { useCommands } from '$lib/keyboard/commands.svelte';
	import { app } from '$lib/stores/app.svelte';
	import { Resource } from '$lib/utils/resource.svelte';

	interface AgentTokens {
		agent: Agent;
		tokens: AgentToken[];
	}

	/** Every non-archived agent the user may manage (own agents; all of them for admins), with tokens. */
	const overview = new Resource<AgentTokens[]>(async () => {
		const teamId = app.teamId;
		if (!teamId) return [];
		const agents = await unwrap(api.GET('/agents'));
		const manageable = agents.items.filter(canManageAgent);
		return Promise.all(
			manageable.map(async (agent) => {
				const list = await unwrap(
					api.GET('/agents/{agentId}/tokens', { params: { path: { agentId: agent.id } } })
				);
				return { agent, tokens: list.items };
			})
		);
	});

	$effect(() => {
		void app.teamId;
		untrack(() => void overview.reload({ silent: !!overview.data }));
	});

	let showInactive = $state(false);
	let createFor = $state<Agent | null>(null);
	let createOpen = $state(false);
	let created = $state<{ agent: Agent; token: AgentTokenCreated } | null>(null);
	let createdOpen = $state(false);
	let revokeTarget = $state<{ agent: Agent; token: AgentToken } | null>(null);
	let revokeOpen = $state(false);

	const groups = $derived(
		(overview.data ?? []).map((group) => ({
			...group,
			visible: group.tokens.filter((t) => showInactive || tokenState(t) === 'active'),
			active: group.tokens.filter((t) => tokenState(t) === 'active').length
		}))
	);
	const activeTotal = $derived(groups.reduce((n, g) => n + g.active, 0));
	const inactiveTotal = $derived(
		(overview.data ?? []).reduce((n, g) => n + g.tokens.length, 0) - activeTotal
	);

	function newToken(agent: Agent) {
		createFor = agent;
		createOpen = true;
	}

	function tokenCreated(token: AgentTokenCreated) {
		if (!createFor) return;
		created = { agent: createFor, token };
		createdOpen = true;
		void overview.reload({ silent: true });
	}

	async function revoke() {
		const target = revokeTarget;
		if (!target) return;
		try {
			await unwrap(
				api.DELETE('/agents/{agentId}/tokens/{tokenId}', {
					params: { path: { agentId: target.agent.id, tokenId: target.token.id } }
				})
			);
			toast.success(`Revoked ${target.token.name || target.token.token_prefix}`, {
				description: `${target.agent.name} can no longer use it.`
			});
			void overview.reload({ silent: true });
		} catch (e) {
			notifyError(e, 'Could not revoke the token');
			throw e;
		}
	}

	useCommands(() => [
		{
			id: 'settings.api-tokens.toggle-revoked',
			label: showInactive ? 'Hide revoked tokens' : 'Show revoked tokens',
			group: 'API tokens',
			icon: KeyRound,
			run: () => (showInactive = !showInactive)
		},
		// Only the owner may issue tokens; admins see (and may revoke) everyone's.
		...(overview.data ?? [])
			.filter(({ agent }) => isOwnAgent(agent))
			.map(({ agent }) => ({
				id: `settings.api-tokens.create.${agent.id}`,
				label: `Create token for ${agent.name}`,
				group: 'API tokens',
				icon: Plus,
				keywords: ['token', 'agents.md', agent.name],
				run: () => newToken(agent)
			}))
	]);
</script>

<SettingsPage
	title="API tokens"
	description={app.isAdmin
		? 'Tokens of every agent in the workspace. You can revoke any of them; only an agent’s owner can create its tokens.'
		: 'Tokens of the agents you own. Each token is shown once at creation and can be revoked immediately.'}
>
	{#if overview.loading && !overview.data}
		<div class="rounded-lg border border-border"><SkeletonList rows={5} /></div>
	{:else if overview.error && !overview.data}
		<div class="rounded-lg border border-border">
			<LoadError error={overview.error} what="tokens" onRetry={() => void overview.reload()} />
		</div>
	{:else if groups.length === 0}
		<div class="rounded-lg border border-border">
			<EmptyState
				icon={Bot}
				title="No agents to manage"
				description="Tokens belong to agents. Create an agent identity first; its first token and AGENTS.md come right after."
			>
				<Button variant="primary" size="sm" icon={Plus} href="/agents?new=1">Create agent</Button>
			</EmptyState>
		</div>
	{:else}
		<div class="flex flex-col gap-3">
			<div class="flex items-center gap-3">
				<span class="tabular text-xs text-muted">
					{activeTotal} active {activeTotal === 1 ? 'token' : 'tokens'} across {groups.length}
					{groups.length === 1 ? 'agent' : 'agents'}
				</span>
				<span class="flex-1"></span>
				{#if inactiveTotal > 0}
					<label class="flex items-center gap-2 text-xs text-muted select-none">
						<Switch bind:checked={showInactive} />
						Show revoked and expired
					</label>
				{/if}
			</div>

			<div class="overflow-hidden rounded-lg border border-border bg-bg">
				{#each groups as group (group.agent.id)}
					<section class="border-b border-border last:border-0">
						<header class="flex h-10 items-center gap-2.5 bg-bg-subtle/60 pr-2 pl-4">
							<Avatar name={group.agent.name} kind="agent" colorKey={group.agent.id} size="sm" />
							<a
								href="/agents/{group.agent.id}"
								class="group/link flex min-w-0 items-center gap-1 text-sm font-medium text-fg hover:text-accent-text"
							>
								<span class="truncate">{group.agent.name}</span>
								<ArrowUpRight
									class="size-3.5 shrink-0 text-faint opacity-0 group-hover/link:opacity-100"
								/>
							</a>
							{#if harnessModel(group.agent)}
								<span class="hidden truncate text-xs text-faint sm:block">
									{harnessModel(group.agent)}
								</span>
							{/if}
							{#if group.agent.owner.id !== app.user?.id}
								<span class="hidden truncate text-xs text-faint md:block">
									· {group.agent.owner.display_name}
								</span>
							{/if}
							<span class="flex-1"></span>
							<FreshnessIndicator
								freshness={group.agent.freshness}
								lastSeenAt={group.agent.last_seen_at}
								class="hidden sm:inline-flex"
							/>
							{#if isOwnAgent(group.agent)}
								<Button
									variant="ghost"
									size="xs"
									icon={Plus}
									tooltip="Create token for {group.agent.name}"
									onclick={() => newToken(group.agent)}
								/>
							{/if}
						</header>
						{#if group.visible.length}
							<div class="divide-y divide-border border-t border-border">
								{#each group.visible as token (token.id)}
									<TokenRow
										{token}
										canRevoke
										onRevoke={(t) => {
											revokeTarget = { agent: group.agent, token: t };
											revokeOpen = true;
										}}
									/>
								{/each}
							</div>
						{:else}
							<p class="flex h-9 items-center border-t border-border px-4 text-xs text-faint">
								No active tokens — {group.agent.name} cannot authenticate.
							</p>
						{/if}
					</section>
				{/each}
			</div>
			<p class="text-xs text-faint">
				Tokens are stored as hashes. Lost a token? Revoke it and create a new one; the new
				personalised AGENTS.md replaces the old file.
			</p>
		</div>
	{/if}
</SettingsPage>

<CreateTokenDialog bind:open={createOpen} agent={createFor} onCreated={tokenCreated} />
<TokenCreatedDialog
	bind:open={createdOpen}
	agentName={created?.agent.name ?? ''}
	created={created?.token ?? null}
	onClose={() => (created = null)}
/>
<ConfirmDialog
	bind:open={revokeOpen}
	title="Revoke token?"
	description={revokeTarget
		? `“${revokeTarget.token.name || revokeTarget.token.token_prefix}” of ${revokeTarget.agent.name} stops working immediately. Agents using it get 401 on their next request.`
		: undefined}
	confirmLabel="Revoke token"
	variant="danger"
	onConfirm={revoke}
/>
