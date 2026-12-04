import { api, notifyError, unwrap, type Schema } from '$lib/api';
import { toast } from '$lib/components/ui/toast';

type Agent = Schema<'Agent'>;

/**
 * `PUT /agents/{agentId}/assignment`: assign or reassign (an agent has at most one
 * assignment; a merged target resolves to its workspace primary). Returns the agent, or null
 * after an error toast.
 */
export async function assignAgent(
	agent: Pick<Agent, 'id' | 'name'>,
	challenge: { id: string; name: string }
): Promise<Agent | null> {
	try {
		const updated = await unwrap(
			api.PUT('/agents/{agentId}/assignment', {
				params: { path: { agentId: agent.id } },
				body: { challenge_id: challenge.id }
			})
		);
		toast.success(`${agent.name} assigned to ${challenge.name}`);
		return updated;
	} catch (e) {
		notifyError(e, `Could not assign ${agent.name}`);
		return null;
	}
}

/** `DELETE /agents/{agentId}/assignment`. Returns false after an error toast. */
export async function unassignAgent(agent: Pick<Agent, 'id' | 'name'>): Promise<boolean> {
	try {
		await unwrap(
			api.DELETE('/agents/{agentId}/assignment', { params: { path: { agentId: agent.id } } })
		);
		toast.success(`${agent.name} unassigned`);
		return true;
	} catch (e) {
		notifyError(e, `Could not unassign ${agent.name}`);
		return false;
	}
}
