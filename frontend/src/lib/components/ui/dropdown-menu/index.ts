/**
 * Dropdown menu (bits-ui DropdownMenu, Centrum styles).
 *
 *   import * as DropdownMenu from '$lib/components/ui/dropdown-menu';
 *
 *   <DropdownMenu.Root>
 *     <DropdownMenu.Trigger>
 *       {#snippet child({ props })}<Button {...props} icon={Ellipsis} aria-label="More" variant="ghost" />{/snippet}
 *     </DropdownMenu.Trigger>
 *     <DropdownMenu.Content>
 *       <DropdownMenu.Item icon={Copy} shortcut="mod+c" onSelect={copy}>Copy link</DropdownMenu.Item>
 *       <DropdownMenu.Separator />
 *       <DropdownMenu.Item variant="danger" icon={Trash}>Delete</DropdownMenu.Item>
 *     </DropdownMenu.Content>
 *   </DropdownMenu.Root>
 */
import { DropdownMenu } from 'bits-ui';
import Content from './DropdownMenuContent.svelte';
import Item from '../menu/MenuItem.svelte';
import CheckboxItem from '../menu/MenuCheckboxItem.svelte';
import RadioItem from '../menu/MenuRadioItem.svelte';
import Separator from '../menu/MenuSeparator.svelte';
import GroupHeading from '../menu/MenuGroupHeading.svelte';
import SubTrigger from '../menu/MenuSubTrigger.svelte';
import SubContent from '../menu/MenuSubContent.svelte';

const Root = DropdownMenu.Root;
const Trigger = DropdownMenu.Trigger;
const Group = DropdownMenu.Group;
const RadioGroup = DropdownMenu.RadioGroup;
const CheckboxGroup = DropdownMenu.CheckboxGroup;
const Sub = DropdownMenu.Sub;

export {
	Root,
	Trigger,
	Content,
	Item,
	CheckboxItem,
	CheckboxGroup,
	RadioGroup,
	RadioItem,
	Separator,
	Group,
	GroupHeading,
	Sub,
	SubTrigger,
	SubContent
};
