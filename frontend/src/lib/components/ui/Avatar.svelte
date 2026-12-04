<script lang="ts" module>
	export type AvatarSize = 'xs' | 'sm' | 'md' | 'lg' | 'xl';
	export const AVATAR_PX: Record<AvatarSize, number> = { xs: 16, sm: 20, md: 24, lg: 32, xl: 40 };
</script>

<script lang="ts">
	import { Bot } from '@lucide/svelte';
	import { cn, hueFor, initials, sizedAvatarUrl } from '$lib/utils';

	interface Props {
		/** Display name (initials and colour are derived from it). */
		name: string;
		/** Humans are circles with initials; agents are rounded squares with a bot glyph. */
		kind?: 'human' | 'agent';
		/** Optional image URL (humans only, e.g. `userAvatarUrl(user)`); initials until it loads or when it fails. */
		src?: string | null;
		size?: AvatarSize;
		/** Stable key for the colour (e.g. user/agent id); defaults to the name. */
		colorKey?: string;
		class?: string;
	}

	let { name, kind = 'human', src, size = 'sm', colorKey, class: className }: Props = $props();

	const px = $derived(AVATAR_PX[size]);
	const hue = $derived(hueFor(colorKey ?? name));
	const text = $derived(size === 'xs' ? initials(name).slice(0, 1) : initials(name));
	const fontSize = $derived({ xs: '8px', sm: '9px', md: '10px', lg: '12px', xl: '14px' }[size]);
	const label = $derived(kind === 'agent' ? `${name} (agent)` : name);
	// Requested at 2x for crisp rendering; lazy, no referrer. A failed URL is not retried.
	const image = $derived(src ? sizedAvatarUrl(src, px * 2) : null);
	let loaded = $state<string | null>(null);
	let failed = $state<string | null>(null);
</script>

{#if kind === 'agent'}
	<span
		role="img"
		aria-label={label}
		class={cn('inline-grid shrink-0 place-items-center border', className)}
		style:width="{px}px"
		style:height="{px}px"
		style:border-radius="{Math.round(px * 0.28)}px"
		style:color="oklch(var(--category-l) var(--category-c) {hue})"
		style:background-color="color-mix(in oklch, oklch(var(--category-l) var(--category-c) {hue})
		16%, var(--surface))"
		style:border-color="color-mix(in oklch, oklch(var(--category-l) var(--category-c) {hue}) 30%,
		transparent)"
	>
		<Bot size={Math.round(px * 0.62)} strokeWidth={size === 'xs' ? 2.25 : 2} aria-hidden="true" />
	</span>
{:else}
	<span
		role="img"
		aria-label={label}
		class={cn('relative inline-grid shrink-0 overflow-hidden rounded-full', className)}
		style="width: {px}px; height: {px}px"
	>
		<span
			aria-hidden="true"
			class="grid size-full place-items-center leading-none font-semibold tracking-[0.02em] select-none"
			style="font-size: {fontSize}; color: var(--avatar-fg); background-color: oklch(var(--avatar-l) var(--avatar-c) {hue});"
		>
			{text}
		</span>
		{#if image && failed !== image}
			<img
				src={image}
				alt=""
				width={px}
				height={px}
				loading="lazy"
				decoding="async"
				referrerpolicy="no-referrer"
				class={cn('absolute inset-0 size-full object-cover', loaded !== image && 'opacity-0')}
				onload={() => (loaded = image)}
				onerror={() => (failed = image)}
			/>
		{/if}
	</span>
{/if}
