<script lang="ts">
	import { ChevronDown } from '@lucide/svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu';
	import Input from '$lib/components/ui/Input.svelte';
	import { MODEL_PROVIDERS, modelValue } from './models';

	/**
	 * The Model field: free text, plus a menu of known models (provider → model → thinking
	 * level) that fills it in.
	 */
	interface Props {
		id: string;
		value?: string;
		placeholder?: string;
		invalid?: boolean;
	}

	let {
		id,
		value = $bindable(''),
		placeholder = 'claude-opus-5-5',
		invalid = false
	}: Props = $props();

	// The menu entry the field's text matches, to mark it in the menu.
	const current = $derived.by(() => {
		for (const provider of MODEL_PROVIDERS) {
			for (const model of provider.models) {
				if (value === model.id) return { provider, model, level: undefined };
				const level = model.levels?.find((l) => value === modelValue(model.id, l));
				if (level) return { provider, model, level };
			}
		}
	});
</script>

<Input
	{id}
	bind:value
	{placeholder}
	maxlength={100}
	autocomplete="off"
	spellcheck={false}
	{invalid}
>
	{#snippet trailing()}
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						{...props}
						variant="ghost"
						size="xs"
						icon={ChevronDown}
						aria-label="Choose a model"
						class="-mr-1"
					/>
				{/snippet}
			</DropdownMenu.Trigger>
			<DropdownMenu.Content align="end" class="w-56">
				{#each MODEL_PROVIDERS as provider (provider.name)}
					<DropdownMenu.Sub>
						<DropdownMenu.SubTrigger
							hint={current?.provider === provider ? current.model.name : undefined}
						>
							{provider.name}
						</DropdownMenu.SubTrigger>
						<DropdownMenu.SubContent class="w-56">
							{#each provider.models as model (model.id)}
								{#if model.levels}
									<DropdownMenu.Sub>
										<DropdownMenu.SubTrigger
											hint={current?.model === model ? (current.level ?? 'default') : undefined}
										>
											{model.name}
										</DropdownMenu.SubTrigger>
										<DropdownMenu.SubContent class="w-40">
											<DropdownMenu.Group>
												<DropdownMenu.GroupHeading>Thinking</DropdownMenu.GroupHeading>
												<DropdownMenu.Item
													checked={value === model.id}
													onSelect={() => (value = model.id)}
												>
													default
												</DropdownMenu.Item>
												{#each model.levels as level (level)}
													<DropdownMenu.Item
														checked={value === modelValue(model.id, level)}
														onSelect={() => (value = modelValue(model.id, level))}
													>
														{level}
													</DropdownMenu.Item>
												{/each}
											</DropdownMenu.Group>
										</DropdownMenu.SubContent>
									</DropdownMenu.Sub>
								{:else}
									<DropdownMenu.Item
										checked={value === model.id}
										onSelect={() => (value = model.id)}
									>
										{model.name}
									</DropdownMenu.Item>
								{/if}
							{/each}
						</DropdownMenu.SubContent>
					</DropdownMenu.Sub>
				{/each}
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	{/snippet}
</Input>
