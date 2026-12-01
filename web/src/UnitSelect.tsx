export const STANDARD_UNITS = [
  { value: "rolls", label: "Rolls" },
  { value: "kg", label: "Kilograms" },
  { value: "pcs", label: "Pieces" },
] as const;

type Props = {
  value: string;
  onChange: (value: string) => void;
  disabled?: boolean;
  ariaLabel?: string;
};

/** Standard unit picker used by sales, billing and production forms. */
export function UnitSelect({ value, onChange, disabled, ariaLabel }: Props) {
  const known = STANDARD_UNITS.some((unit) => unit.value === value);
  return (
    <select
      value={value}
      onChange={(event) => onChange(event.target.value)}
      disabled={disabled}
      aria-label={ariaLabel ?? "Unit"}
    >
      {!known && value !== "" && <option value={value}>{value}</option>}
      {STANDARD_UNITS.map((unit) => (
        <option key={unit.value} value={unit.value}>{unit.label}</option>
      ))}
    </select>
  );
}
