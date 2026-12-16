"use client";

import * as Dialog from "@radix-ui/react-dialog";
import * as Select from "@radix-ui/react-select";
import {Check, ChevronDown, ChevronUp, X} from "lucide-react";
import type {ReactNode} from "react";

export function Picker({id, value, onChange, options, placeholder, disabled, label, icon, compact}: {
  id?: string;
  value: string;
  onChange: (value: string) => void;
  options: {value: string; label: string}[];
  placeholder: string;
  disabled?: boolean;
  label?: string;
  icon?: ReactNode;
  compact?: boolean;
}) {
  return <Select.Root value={value} onValueChange={onChange} disabled={disabled}>
    <Select.Trigger id={id} aria-label={label} className={compact ? "control-field picker picker-compact" : "control-field picker"}>
      {icon}
      <span className="picker-value truncate"><Select.Value placeholder={placeholder}/></span>
      <Select.Icon className="shrink-0 text-raft-muted"><ChevronDown size={15}/></Select.Icon>
    </Select.Trigger>
    <Select.Portal>
      <Select.Content position="popper" align={compact ? "end" : "start"} sideOffset={6} collisionPadding={12} className={compact ? "picker-content picker-compact-content" : "picker-content"}>
        <Select.ScrollUpButton className="picker-scroll"><ChevronUp size={15}/></Select.ScrollUpButton>
        <Select.Viewport>
          {options.map(option => <Select.Item key={option.value} value={option.value} className="picker-item">
            <Select.ItemText>{option.label}</Select.ItemText>
            <Select.ItemIndicator className="picker-indicator"><Check size={15}/></Select.ItemIndicator>
          </Select.Item>)}
        </Select.Viewport>
        <Select.ScrollDownButton className="picker-scroll"><ChevronDown size={15}/></Select.ScrollDownButton>
      </Select.Content>
    </Select.Portal>
  </Select.Root>;
}

export function Modal({open, onOpenChange, title, description, children}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  description: string;
  children: ReactNode;
}) {
  return <Dialog.Root open={open} onOpenChange={onOpenChange}>
    <Dialog.Portal>
      <Dialog.Overlay className="modal-overlay"/>
      <Dialog.Content className="modal-content">
        <Dialog.Title className="text-xl font-semibold tracking-tight">{title}</Dialog.Title>
        <Dialog.Description className="mt-1.5 pr-5 text-sm leading-relaxed text-raft-muted">{description}</Dialog.Description>
        <Dialog.Close className="icon-button modal-close" aria-label="Close dialog"><X size={18}/></Dialog.Close>
        <div className="mt-6">{children}</div>
      </Dialog.Content>
    </Dialog.Portal>
  </Dialog.Root>;
}
