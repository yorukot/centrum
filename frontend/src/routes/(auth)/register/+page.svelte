<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { Mail } from '@lucide/svelte';
	import { ApiError, api, unwrap } from '$lib/api';
	import { setupRequired, workspaceOf } from '$lib/api/workspace';
	import Button from '$lib/components/ui/Button.svelte';
	import Field from '$lib/components/ui/Field.svelte';
	import Input from '$lib/components/ui/Input.svelte';
	import { app } from '$lib/stores/app.svelte';
	import AuthHeader from '../AuthHeader.svelte';

	const inviteParam = page.url.searchParams.get('invite') ?? '';

	let name = $state('');
	let email = $state('');
	let password = $state('');
	let invite = $state(inviteParam);
	let showInvite = $state(!!inviteParam);
	/**
	 * No workspace yet (`GET /info` `setup_required`): this account creates it and owns it.
	 * The server ignores invite codes then, so the field is hidden.
	 */
	let setup = $state(false);
	/**
	 * Sign-up needs an invite: `GET /info` says `allow_signup: false`, or the server answered
	 * `signup-disabled`. The invite field is then required.
	 */
	let inviteOnly = $state(false);
	let inviteInput = $state<HTMLInputElement | null>(null);
	let busy = $state(false);
	let error = $state<string | null>(null);
	let fieldErrors = $state<Record<string, string>>({});

	$effect(() => {
		void unwrap(api.GET('/info'))
			.then((info) => {
				setup = setupRequired(info);
				inviteOnly = !setup && !info.allow_signup;
				// Outside bootstrap an invite is how people join: show the field up front.
				showInvite = !setup;
			})
			.catch(() => {});
	});

	/** Accept a full invite link (`…/invite/<code>`) or a bare code. */
	const inviteCode = $derived.by(() => {
		const value = invite.trim();
		return value.match(/\/invite\/([^/?#\s]+)/)?.[1] ?? value;
	});

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		busy = true;
		error = null;
		fieldErrors = {};
		try {
			const me = await unwrap(
				api.POST('/auth/register', {
					body: {
						display_name: name.trim(),
						email: email.trim(),
						password,
						...(inviteCode && !setup ? { invite_code: inviteCode } : {})
					}
				})
			);
			app.reset();
			await goto(workspaceOf(me) ? '/' : '/join', { replaceState: true });
		} catch (e) {
			if (!(e instanceof ApiError)) error = 'Could not create the account';
			else if (e.is('validation')) fieldErrors = e.fieldErrors;
			else if (e.is('email-taken')) fieldErrors = { email: 'An account with this email exists.' };
			else if (e.is('signup-disabled')) {
				setup = false;
				inviteOnly = showInvite = true;
				fieldErrors = { invite_code: 'Paste the invite link or code you were sent.' };
				queueMicrotask(() => inviteInput?.focus());
			} else if (e.is('invite-expired'))
				fieldErrors = { invite_code: 'This invite has expired. Ask for a new link.' };
			else if (e.is('invite-used'))
				fieldErrors = { invite_code: 'This invite was already used. Ask for a new link.' };
			else if (e.status === 404 && inviteCode)
				fieldErrors = { invite_code: 'Unknown invite code.' };
			else error = e.message;
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head><title>Create account · Centrum</title></svelte:head>

{#if setup}
	<AuthHeader title="Create the first account" subtitle="You'll own this workspace." />
{:else}
	<AuthHeader
		title="Create your account"
		subtitle={inviteParam
			? 'Accept your invite to join the workspace.'
			: 'Join the workspace on Centrum.'}
	/>
{/if}

{#if inviteOnly && !inviteParam}
	<div
		role="status"
		class="mb-5 flex items-start gap-2.5 rounded-lg border border-border bg-bg-subtle px-3 py-2.5 text-xs text-muted"
	>
		<Mail class="mt-px size-4 shrink-0 text-faint" />
		<span>
			<span class="font-medium text-fg">Sign-up is invite-only.</span>
			Ask an owner for an invite link, then open it or paste it below.
		</span>
	</div>
{/if}

<form class="flex flex-col gap-4" onsubmit={submit} novalidate>
	<Field label="Display name" for="name" error={fieldErrors.display_name}>
		<Input
			id="name"
			autocomplete="name"
			placeholder="Ada Park"
			bind:value={name}
			invalid={!!fieldErrors.display_name}
			required
		/>
	</Field>
	<Field label="Email" for="email" error={fieldErrors.email}>
		<Input
			id="email"
			type="email"
			autocomplete="email"
			placeholder="you@example.com"
			bind:value={email}
			invalid={!!fieldErrors.email}
			required
		/>
	</Field>
	<Field label="Password" for="password" hint="At least 8 characters." error={fieldErrors.password}>
		<Input
			id="password"
			type="password"
			autocomplete="new-password"
			bind:value={password}
			invalid={!!fieldErrors.password}
			required
		/>
	</Field>
	{#if setup}
		<!-- Bootstrap: no invite needed (the server ignores one). -->
	{:else if showInvite}
		<Field
			label="Invite"
			for="invite"
			optional={!inviteOnly}
			hint={inviteOnly && !fieldErrors.invite_code
				? 'The invite link or the code at its end.'
				: undefined}
			error={fieldErrors.invite_code}
		>
			<Input
				id="invite"
				bind:ref={inviteInput}
				bind:value={invite}
				placeholder="Paste the invite link or code"
				inputClass="font-mono"
				invalid={!!fieldErrors.invite_code}
				required={inviteOnly}
			/>
		</Field>
	{:else}
		<button
			type="button"
			class="-mt-1 self-start text-xs text-muted hover:text-fg"
			onclick={() => (showInvite = true)}
		>
			I have an invite code
		</button>
	{/if}
	{#if error}
		<p role="alert" class="-mt-1 text-xs text-danger">{error}</p>
	{/if}
	<Button
		type="submit"
		variant="primary"
		class="mt-1 w-full"
		loading={busy}
		disabled={!name.trim() || !email.trim() || !password || (inviteOnly && !inviteCode)}
	>
		Create account
	</Button>
</form>

<p class="mt-6 text-center text-sm text-muted">
	Already have an account?
	<a href="/login" class="font-medium text-fg hover:text-accent-text">Log in</a>
</p>
