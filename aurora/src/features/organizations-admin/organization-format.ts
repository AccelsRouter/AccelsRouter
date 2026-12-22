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
// The org's allowed_models is stored as a JSON array string; parse it for the
// admin editor (empty/invalid → []).
export function parseModelsField(s?: string): string[] {
  if (!s) return []
  try {
    const v: unknown = JSON.parse(s)
    return Array.isArray(v)
      ? v.filter((x): x is string => typeof x === 'string')
      : []
  } catch {
    return []
  }
}

export function fmtTime(unixSec: number): string {
  if (!unixSec) return '-'
  return new Date(unixSec * 1000).toLocaleString()
}
