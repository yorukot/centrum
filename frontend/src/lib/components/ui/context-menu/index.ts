/**
 * Right-click menu (bits-ui ContextMenu). Items are shared with the dropdown menu.
 *
 *   import * as ContextMenu from '$lib/components/ui/context-menu';
 *
 *   <ContextMenu.Root>
 *     <ContextMenu.Trigger>{#snippet child({ props })}<ListRow {...props}>…</ListRow>{/snippet}</ContextMenu.Trigger>
 *     <ContextMenu.Content>
 *       <ContextMenu.Item icon={Link} onSelect={copyLink}>Copy link</ContextMenu.Item>
 *     </ContextMenu.Content>
 *   </ContextMenu.Root>
 */
import { ContextMenu } from 'bits-ui';
import Content from './ContextMenuContent.svelte';
import Item from '../menu/MenuItem.svelte';
import CheckboxItem from '../menu/MenuCheckboxItem.svelte';
import RadioItem from '../menu/MenuRadioItem.svelte';
import Separator from '../menu/MenuSeparator.svelte';
import GroupHeading from '../menu/MenuGroupHeading.svelte';
import SubTrigger from '../menu/MenuSubTrigger.svelte';
import SubContent from '../menu/MenuSubContent.svelte';

const Root = ContextMenu.Root;
const Trigger = ContextMenu.Trigger;
const Group = ContextMenu.Group;
const RadioGroup = ContextMenu.RadioGroup;
const CheckboxGroup = ContextMenu.CheckboxGroup;
const Sub = ContextMenu.Sub;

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
