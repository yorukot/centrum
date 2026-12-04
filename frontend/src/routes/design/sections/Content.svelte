<script lang="ts">
	import { Download } from '@lucide/svelte';
	import MessageKindBadge from '$lib/components/domain/MessageKindBadge.svelte';
	import ParticipantChip from '$lib/components/domain/ParticipantChip.svelte';
	import Avatar from '$lib/components/ui/Avatar.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import CodeBlock from '$lib/components/ui/CodeBlock.svelte';
	import CopyButton from '$lib/components/ui/CopyButton.svelte';
	import Markdown from '$lib/components/ui/Markdown.svelte';
	import RelativeTime from '$lib/components/ui/RelativeTime.svelte';
	import { agentsMd, markdownSample, messages } from '../fixtures';
	import Section from '../Section.svelte';
	import Specimen from '../Specimen.svelte';
</script>

<Section
	id="content"
	title="Content"
	description="Markdown is rendered with marked and sanitised with DOMPurify (links open in a new tab, no inline styles). Code blocks get a copy button."
>
	<div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
		<Specimen label="Markdown" code="<Markdown content />" class="block">
			<Markdown content={markdownSample} />
		</Specimen>
		<div class="flex min-w-0 flex-col gap-4">
			<Specimen label="CodeBlock" code="<CodeBlock code language filename />" class="block">
				<CodeBlock code={agentsMd} filename="AGENTS.md" language="markdown" />
			</Specimen>
			<Specimen label="CopyButton" code="<CopyButton value label />">
				<code class="rounded-sm border border-border bg-bg-muted px-1.5 py-0.5 font-mono text-xs">
					ctm_4f2a9c1e…
				</code>
				<CopyButton value="ctm_4f2a9c1e00000000" />
				<CopyButton
					value="https://centrum.example.com/invite/7KQ2-MX9P"
					label="Copy invite link"
					variant="secondary"
				>
					Copy invite link
				</CopyButton>
				<Button size="sm" variant="ghost" icon={Download}>Download</Button>
			</Specimen>
		</div>
	</div>

	<Specimen
		label="Message timeline (composition)"
		code="ParticipantChip · MessageKindBadge · RelativeTime · Markdown"
		flush
	>
		<ol class="flex flex-col divide-y divide-border">
			{#each messages as m (m.id)}
				<li class="flex gap-3 px-4 py-3.5">
					<Avatar
						name={m.sender.name}
						kind={m.sender.kind}
						colorKey={m.sender.id}
						size="md"
						class="mt-0.5"
					/>
					<div class="flex min-w-0 flex-1 flex-col gap-1.5">
						<div class="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs">
							<span class="text-sm font-medium text-fg">{m.sender.name}</span>
							{#if m.sender.owner}<span class="text-faint">· {m.sender.owner}</span>{/if}
							<MessageKindBadge kind={m.kind} hideDiscussion />
							<span class="text-faint">→</span>
							{#if m.recipients === 'all'}
								<span class="text-muted">Everyone</span>
							{:else}
								{#each m.recipients as r (r.id)}
									<ParticipantChip kind={r.kind} name={r.name} id={r.id} size="sm" />
								{/each}
							{/if}
							<span class="flex-1"></span>
							<RelativeTime date={m.createdAt} class="text-faint" />
						</div>
						<Markdown content={m.content} />
					</div>
				</li>
			{/each}
		</ol>
	</Specimen>
</Section>
