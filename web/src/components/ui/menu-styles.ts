export const menuContentClass = [
  'z-[60] min-w-48 overflow-hidden rounded-lg border border-border bg-popover p-1 text-popover-foreground shadow-lg outline-none',
  'data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:zoom-in-[0.97]',
  'data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=closed]:zoom-out-[0.97]',
  'data-[side=bottom]:slide-in-from-top-1 data-[side=top]:slide-in-from-bottom-1 duration-150',
].join(' ')

export const menuItemClass = [
  'relative flex h-8 cursor-default select-none items-center gap-2.5 rounded-md px-2 text-sm outline-none',
  'data-[highlighted]:bg-hover data-[disabled]:pointer-events-none data-[disabled]:opacity-50',
  '[&_svg]:size-4 [&_svg]:shrink-0 [&_svg]:text-muted-foreground',
  'pointer-coarse:h-11',
].join(' ')

export const menuItemDestructiveClass =
  'text-destructive data-[highlighted]:bg-destructive-soft [&_svg]:text-destructive'

export const menuSeparatorClass = '-mx-1 my-1 h-px bg-border'

export const menuLabelClass = 'px-2 pt-1.5 pb-1 text-xs font-medium text-muted-foreground'
