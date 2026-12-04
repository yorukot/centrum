<script lang="ts">
	import { api, notifyError, unwrap } from '$lib/api';
	import ConfirmDialog from '$lib/components/ui/ConfirmDialog.svelte';
	import { toast } from '$lib/components/ui/toast';
	import TokenCreatedDialog from './TokenCreatedDialog.svelte';
	import {
		tokenLifetimeDays,
		tokenState,
		type Agent,
		type AgentToken,
		type AgentTokenCreated
	} from './agents';

	/**
	 * "Rotate token" (there is no rotate endpoint): after confirming, create a new token (the
	 * newest active token's name and lifetime) and revoke every other active token, then show
	 * the new AGENTS.md once. The secret is dropped when the success dialog closes.
	 */
	interface Props {
		/** The confirmation step; the success dialog opens on its own afterwards. */
		open?: boolean;
		agent: Pick<Agent, 'id' | 'name'> | null;
		/** After rotating, with the new token's record (no secret). */
		onRotated?: (token: AgentToken) => void;
	}

	let { open = $bindable(false), agent, onRotated }: Props = $props();

	let created = $state<AgentTokenCreated | null>(null);
	let createdOpen = $state(false);
	let agentName = $state('');

	async function rotate() {
		const target = agent;
		if (!target) return;
		const agentId = target.id;
		let next: AgentTokenCreated;
		let active: AgentToken[];
		try {
			const list = await unwrap(
				api.GET('/agents/{agentId}/tokens', { params: { path: { agentId } } })
			);
			active = list.items
				.filter((t) => tokenState(t) === 'active')
				.sort((a, b) => Date.parse(b.created_at) - Date.parse(a.created_at));
			const newest = active[0];
			// New token first, so a failure never leaves the agent without one.
			next = await unwrap(
				api.POST('/agents/{agentId}/tokens', {
					params: { path: { agentId } },
					body: {
						name: newest?.name || 'default',
						expires_in_days: newest ? tokenLifetimeDays(newest) : null
					}
				})
			);
		} catch (e) {
			notifyError(e, 'Could not rotate the token');
			throw e;
		}
		const kept: string[] = [];
		for (const token of active) {
			try {
				await unwrap(
					api.DELETE('/agents/{agentId}/tokens/{tokenId}', {
						params: { path: { agentId, tokenId: token.id } }
					})
				);
			} catch {
				kept.push(token.name || token.token_prefix);
			}
		}
		if (kept.length) {
			toast.error('New token created, but not every old token was revoked', {
				description: `Still active: ${kept.join(', ')}. Revoke them on the agent's page.`
			});
		}
		agentName = target.name;
		created = next;
		createdOpen = true;
		onRotated?.(next.token);
	}
</script>

<ConfirmDialog
	bind:open
	title={agent ? `Rotate token for ${agent.name}?` : 'Rotate token?'}
	description="The agent's current token stops working immediately."
	confirmLabel="Rotate token"
	onConfirm={rotate}
/>
<TokenCreatedDialog
	bind:open={createdOpen}
	{agentName}
	{created}
	rotated
	onClose={() => (created = null)}
/>
