<script lang="ts">
	import {
		Download,
		FileArchive,
		FileCode,
		FileText,
		GitMerge,
		Paperclip,
		Upload
	} from '@lucide/svelte';
	import { ApiError, api, unwrap, type Schema } from '$lib/api';
	import Avatar from '$lib/components/ui/Avatar.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import RelativeTime from '$lib/components/ui/RelativeTime.svelte';
	import Skeleton from '$lib/components/ui/Skeleton.svelte';
	import Spinner from '$lib/components/ui/Spinner.svelte';
	import { toast } from '$lib/components/ui/toast';
	import { cn, userAvatarUrl } from '$lib/utils';
	import { actorName, formatBytes } from './format';

	type Attachment = Schema<'Attachment'>;

	/**
	 * Provider attachments (read-only, downloaded through the backend) and shared artifacts
	 * (uploaded in Centrum by humans or agents). Drop files anywhere on the section, or call
	 * `upload(files)` from a page-level drop handler.
	 */
	interface Props {
		challengeId: string;
		attachments: Attachment[] | undefined;
		loading?: boolean;
		error?: ApiError | null;
		/** Names of workspace challenges, to label files that came through a merged one. */
		challengeNames?: Map<string, string>;
		maxBytes?: number;
		onUploaded?: (attachment: Attachment) => void;
	}

	let {
		challengeId,
		attachments,
		loading = false,
		error = null,
		challengeNames,
		maxBytes,
		onUploaded
	}: Props = $props();

	let uploading = $state<string[]>([]);
	let dragging = $state(0);
	let input = $state<HTMLInputElement | null>(null);

	const provider = $derived((attachments ?? []).filter((a) => a.kind === 'provider'));
	const artifacts = $derived((attachments ?? []).filter((a) => a.kind === 'artifact'));

	export async function upload(files: FileList | File[]) {
		for (const file of Array.from(files)) {
			if (maxBytes && file.size > maxBytes) {
				toast.error(`${file.name} is too large`, {
					description: `The limit is ${formatBytes(maxBytes)}.`
				});
				continue;
			}
			uploading = [...uploading, file.name];
			try {
				const form = new FormData();
				form.append('file', file, file.name);
				const attachment = await unwrap(
					api.POST('/challenges/{challengeId}/attachments', {
						params: { path: { challengeId } },
						body: form as unknown as Schema<'UploadArtifactForm'>
					})
				);
				onUploaded?.(attachment);
				toast.success(`Uploaded ${attachment.name}`);
			} catch (e) {
				toast.error(`Could not upload ${file.name}`, {
					description: e instanceof Error ? e.message : undefined
				});
			} finally {
				uploading = uploading.filter((n) => n !== file.name);
			}
		}
	}

	function iconFor(file: Attachment) {
		const name = file.name.toLowerCase();
		if (/\.(zip|tar|gz|tgz|xz|7z|rar)$/.test(name)) return FileArchive;
		if (/\.(py|c|cpp|rs|go|js|ts|sh|rb|java|sage|sol)$/.test(name)) return FileCode;
		if (/\.(txt|md|log|csv|json|pcap|pcapng)$/.test(name)) return FileText;
		return Paperclip;
	}

	function ondrop(event: DragEvent) {
		event.preventDefault();
		event.stopPropagation();
		dragging = 0;
		if (event.dataTransfer?.files.length) void upload(event.dataTransfer.files);
	}
</script>

{#snippet fileRow(file: Attachment)}
	{@const Icon = iconFor(file)}
	{@const via = file.challenge_id !== challengeId ? challengeNames?.get(file.challenge_id) : null}
	<div
		class={cn(
			'group/file flex h-9 items-center gap-2.5 px-3 text-sm',
			file.removed_at && 'opacity-60'
		)}
	>
		<Icon class="size-4 shrink-0 text-muted" />
		<a
			href={file.download_url}
			download
			class="min-w-0 truncate text-fg hover:underline"
			title={file.description || file.name}
		>
			{file.name}
		</a>
		{#if via}
			<span
				class="flex shrink-0 items-center gap-1 text-2xs text-faint"
				title="Uploaded through {via}"
			>
				<GitMerge class="size-3" />{via}
			</span>
		{/if}
		{#if file.removed_at}
			<span class="shrink-0 text-2xs text-faint">removed by provider</span>
		{/if}
		<span class="flex-1"></span>
		{#if file.size !== null}
			<span class="shrink-0 tabular text-xs text-faint">{formatBytes(file.size)}</span>
		{/if}
		<span class="hidden w-36 shrink-0 items-center justify-end gap-1.5 text-xs text-muted sm:flex">
			{#if file.kind === 'artifact'}
				{#if file.uploaded_by.kind === 'agent' && file.uploaded_by.agent}
					<Avatar
						name={file.uploaded_by.agent.name}
						kind="agent"
						colorKey={file.uploaded_by.agent.id}
						size="xs"
					/>
				{:else if file.uploaded_by.user}
					<Avatar
						name={file.uploaded_by.user.display_name}
						src={userAvatarUrl(file.uploaded_by.user)}
						colorKey={file.uploaded_by.user.id}
						size="xs"
					/>
				{/if}
				<span class="truncate">{actorName(file.uploaded_by)}</span>
			{:else}
				<span class="text-faint">Provider</span>
			{/if}
		</span>
		<RelativeTime
			date={file.created_at}
			class="hidden w-14 shrink-0 text-right text-xs text-faint sm:block"
		/>
		<Button
			variant="ghost"
			size="xs"
			icon={Download}
			href={file.download_url}
			download
			tooltip="Download"
			class="shrink-0"
		/>
	</div>
{/snippet}

<section
	aria-label="Files"
	class={cn(
		'relative flex flex-col rounded-lg border border-border transition-colors',
		dragging > 0 && 'border-accent bg-accent-subtle/40'
	)}
	ondragenter={(e) => {
		if (e.dataTransfer?.types.includes('Files')) dragging++;
	}}
	ondragleave={() => (dragging = Math.max(0, dragging - 1))}
	ondragover={(e) => e.preventDefault()}
	{ondrop}
>
	<header class="flex h-9 items-center gap-2 border-b border-border px-3">
		<h2 class="text-xs font-medium text-muted">Files</h2>
		<span class="tabular text-xs text-faint">{(attachments ?? []).length || ''}</span>
		<span class="flex-1"></span>
		{#if uploading.length}
			<span class="flex items-center gap-1.5 text-xs text-muted">
				<Spinner size={12} />Uploading {uploading[0]}{uploading.length > 1
					? ` +${uploading.length - 1}`
					: ''}
			</span>
		{/if}
		<input
			bind:this={input}
			type="file"
			multiple
			class="hidden"
			onchange={(e) => {
				const files = (e.currentTarget as HTMLInputElement).files;
				if (files?.length) void upload(files);
				(e.currentTarget as HTMLInputElement).value = '';
			}}
		/>
		<Button variant="ghost" size="xs" icon={Upload} onclick={() => input?.click()}>
			Upload artifact
		</Button>
	</header>

	{#if loading && !attachments}
		<div class="flex flex-col gap-2 p-3">
			<Skeleton class="h-4 w-56" />
			<Skeleton class="h-4 w-40" />
		</div>
	{:else if error && !attachments}
		<p class="px-3 py-3 text-xs text-muted">
			{error.status === 501
				? 'Attachments are not available on this server yet.'
				: `Could not load files: ${error.message}`}
		</p>
	{:else}
		{#if provider.length}
			<div class="flex flex-col divide-y divide-border/60">
				{#each provider as file (file.id)}{@render fileRow(file)}{/each}
			</div>
		{/if}
		{#if artifacts.length}
			<div class={cn('flex flex-col', provider.length && 'border-t border-border')}>
				<p class="px-3 pt-2 pb-1 text-2xs font-medium text-faint">Shared artifacts</p>
				<div class="flex flex-col divide-y divide-border/60">
					{#each artifacts as file (file.id)}{@render fileRow(file)}{/each}
				</div>
			</div>
		{/if}
		{#if !provider.length && !artifacts.length}
			<button
				type="button"
				onclick={() => input?.click()}
				class="flex h-14 items-center justify-center gap-2 text-xs text-faint hover:text-muted"
			>
				<Upload class="size-3.5" />Drop files here to share them with everyone on this challenge
			</button>
		{:else}
			<p class="border-t border-border/60 px-3 py-1.5 text-2xs text-faint">
				Drop files on this section to upload them as shared artifacts.
			</p>
		{/if}
	{/if}

	{#if dragging > 0}
		<div
			class="pointer-events-none absolute inset-0 grid place-items-center rounded-lg bg-bg/70 text-sm font-medium text-accent-text"
		>
			Drop to upload
		</div>
	{/if}
</section>
