/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/

/** Largest RPM a rule may hold; mirrors setting.MaxModelRequestRPM on the backend. */
export const MAX_RPM = 1_000_000

export type RPMGroupEntry = {
  group: string
  rpm: number
}

function isValidRPM(value: unknown): value is number {
  return (
    typeof value === 'number' &&
    Number.isInteger(value) &&
    value >= 0 &&
    value <= MAX_RPM
  )
}

/** The ModelRequestRPMGroup option: a JSON object of group name → RPM. Empty means none. */
export function isValidRPMGroupJSON(value: string): boolean {
  if (value.trim() === '') return true
  try {
    const parsed: unknown = JSON.parse(value)
    if (
      typeof parsed !== 'object' ||
      parsed === null ||
      Array.isArray(parsed)
    ) {
      return false
    }
    return Object.values(parsed).every(isValidRPM)
  } catch {
    return false
  }
}

export function parseRPMGroups(value: string): RPMGroupEntry[] {
  if (!isValidRPMGroupJSON(value) || value.trim() === '') return []
  const parsed = JSON.parse(value) as Record<string, number>
  return Object.entries(parsed).map(([group, rpm]) => ({ group, rpm }))
}

export function serializeRPMGroups(entries: RPMGroupEntry[]): string {
  return JSON.stringify(
    Object.fromEntries(entries.map((entry) => [entry.group, entry.rpm])),
    null,
    2
  )
}
