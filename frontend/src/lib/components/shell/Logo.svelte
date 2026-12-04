<script lang="ts">
	import { cn } from '$lib/utils';

	interface Props {
		/** Pixel size of the mark. */
		size?: number;
		/** Show the "Centrum" wordmark next to the mark. */
		wordmark?: boolean;
		class?: string;
	}

	let { size = 20, wordmark = false, class: className }: Props = $props();
</script>

<!--
	The Centrum mark (official artwork, 256-unit grid): seven blades around an indigo
	core. The two blade tones swap with the theme so the dark blades stay visible on
	dark surfaces; the core keeps the brand indigo.
-->
<span
	class={cn('centrum-logo inline-flex items-center text-fg', className)}
	style:gap="{Math.round(size * 0.42)}px"
>
	<svg width={size} height={size} viewBox="0 0 256 256" fill="none" role="img" aria-label="Centrum">
		<g class="tone-soft">
			<path
				d="M83.47 83.62L83.47 18.94A4.69 4.69 0 0 1 85.82 14.88L104.56 4.06A4.69 4.69 0 0 1 111.59 8.12L111.59 73.07A4.69 4.69 0 0 1 109.25 77.12L62.85 103.92A4.69 4.69 0 0 1 58.16 103.92L11.29 76.85A4.69 4.69 0 0 1 8.95 72.79L8.95 61.97A4.69 4.69 0 0 1 11.29 57.91L20.66 52.5A4.69 4.69 0 0 1 25.35 52.5L81.36 84.84A1.41 1.41 0 0 0 83.47 83.62Z"
			/>
			<path
				d="M193.15 103.92L174.4 93.09A4.69 4.69 0 0 1 174.4 84.97L230.65 52.5A4.69 4.69 0 0 1 235.34 52.5L244.71 57.91A4.69 4.69 0 0 1 247.05 61.97L247.05 72.79A4.69 4.69 0 0 1 244.71 76.85L197.84 103.92A4.69 4.69 0 0 1 193.15 103.92Z"
			/>
			<path
				d="M51.13 221.09L32.38 210.27A4.69 4.69 0 0 1 32.38 202.15L88.63 169.67A4.69 4.69 0 0 1 93.32 169.67L109.25 178.88A4.69 4.69 0 0 1 111.59 182.93L111.59 247.88A4.69 4.69 0 0 1 104.56 251.94L85.82 241.12A4.69 4.69 0 0 1 83.47 237.06L83.47 207.56A1.41 1.41 0 0 0 81.36 206.34L55.82 221.09A4.69 4.69 0 0 1 51.13 221.09Z"
			/>
		</g>
		<g class="tone-strong">
			<path
				d="M165.5 87.95L146.75 77.12A4.69 4.69 0 0 1 144.41 73.07L144.41 8.12A4.69 4.69 0 0 1 151.44 4.06L170.18 14.88A4.69 4.69 0 0 1 172.53 18.94L172.53 83.89A4.69 4.69 0 0 1 165.5 87.95Z"
			/>
			<path
				d="M74.57 115.55L74.57 137.2A4.69 4.69 0 0 1 72.22 141.26L15.98 173.73A4.69 4.69 0 0 1 8.95 169.67L8.95 148.03A4.69 4.69 0 0 1 11.29 143.97L67.54 111.49A4.69 4.69 0 0 1 74.57 115.55Z"
			/>
			<path
				d="M181.43 137.2L181.43 115.55A4.69 4.69 0 0 1 188.46 111.49L244.71 143.97A4.69 4.69 0 0 1 247.05 148.03L247.05 169.67A4.69 4.69 0 0 1 240.02 173.73L183.78 141.26A4.69 4.69 0 0 1 181.43 137.2Z"
			/>
			<path
				d="M167.37 169.67L223.62 202.15A4.69 4.69 0 0 1 223.62 210.27L204.87 221.09A4.69 4.69 0 0 1 200.18 221.09L174.64 206.34A1.41 1.41 0 0 0 172.53 207.56L172.53 237.06A4.69 4.69 0 0 1 170.18 241.12L151.44 251.94A4.69 4.69 0 0 1 144.41 247.88L144.41 182.93A4.69 4.69 0 0 1 146.75 178.88L162.68 169.67A4.69 4.69 0 0 1 167.37 169.67Z"
			/>
		</g>
		<path
			class="tone-core"
			d="M121.7 159.22L96.78 134.3A8.91 8.91 0 0 1 96.78 121.7L121.7 96.78A8.91 8.91 0 0 1 134.3 96.78L159.22 121.7A8.91 8.91 0 0 1 159.22 134.3L134.3 159.22A8.91 8.91 0 0 1 121.7 159.22Z"
		/>
	</svg>
	{#if wordmark}
		<span class="wordmark" style:font-size="{Math.round(size * 0.73)}px">Centrum</span>
	{/if}
</span>

<style>
	/* Wordmark face: Audiowide (SIL OFL 1.1, see static/fonts/Audiowide-OFL.txt), self-hosted. */
	@font-face {
		font-family: 'Centrum Wordmark';
		src: url('/fonts/audiowide-400.woff2') format('woff2');
		font-weight: 400;
		font-style: normal;
		font-display: block;
	}
	.wordmark {
		font-family: 'Centrum Wordmark', var(--font-sans, system-ui), sans-serif;
		font-weight: 400;
		letter-spacing: 0.02em;
		line-height: 1;
		white-space: nowrap;
	}
	.centrum-logo {
		--logo-soft: #b1b4c2;
		--logo-strong: #25252a;
		--logo-core: #5761ce;
	}
	:global([data-theme='dark']) .centrum-logo {
		--logo-soft: #5e6170;
		--logo-strong: #e6e7ec;
		--logo-core: #6670dc;
	}
	.tone-soft {
		fill: var(--logo-soft);
	}
	.tone-strong {
		fill: var(--logo-strong);
	}
	.tone-core {
		fill: var(--logo-core);
	}
</style>
