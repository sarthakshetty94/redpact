import { useId } from "react";

// Choice is a settings row that picks one of a few short options.
export function Choice<T extends string>({
  label,
  options,
  value,
  onValue,
}: {
  label: string;
  options: readonly { name: string; value: T }[];
  value: T;
  onValue: (value: T) => void;
}) {
  const id = useId();
  return (
    <div className="flex flex-wrap items-center justify-between gap-2 py-4">
      <span id={id} className="text-sm font-medium">
        {label}
      </span>
      <div role="radiogroup" aria-labelledby={id} className="flex rounded-lg bg-muted p-0.5">
        {options.map((option) => (
          <button
            key={option.name}
            type="button"
            role="radio"
            aria-checked={value === option.value}
            onClick={() => onValue(option.value)}
            className="rounded-md px-2.5 py-1 text-xs text-muted-foreground aria-checked:bg-background aria-checked:text-foreground aria-checked:shadow-xs"
          >
            {option.name}
          </button>
        ))}
      </div>
    </div>
  );
}
