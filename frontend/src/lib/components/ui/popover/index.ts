/**
 * Popover (bits-ui Popover, Centrum styles).
 *
 *   import * as Popover from '$lib/components/ui/popover';
 *
 *   <Popover.Root bind:open>
 *     <Popover.Trigger>{#snippet child({ props })}<Button {...props}>Filter</Button>{/snippet}</Popover.Trigger>
 *     <Popover.Content class="w-80">…</Popover.Content>
 *   </Popover.Root>
 */
import { Popover } from 'bits-ui';
import Content from './PopoverContent.svelte';

const Root = Popover.Root;
const Trigger = Popover.Trigger;
const Close = Popover.Close;

export { Root, Trigger, Content, Close };
