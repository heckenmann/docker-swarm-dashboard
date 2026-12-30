import { useAtomValue } from 'jotai'
import { localeAtom, timeZoneAtom } from '../store/atoms/uiAtoms'
import { toDefaultDateTimeString } from '../constants/DefaultDateTimeFormat'

/**
 * Use the same timestamp preferences in lists and detail views.
 * @returns {Function} Formatter for dates or ISO timestamps.
 */
export function useDateTimeFormat() {
  const locale = useAtomValue(localeAtom)
  const timeZone = useAtomValue(timeZoneAtom)
  return (value) => toDefaultDateTimeString(value, locale, timeZone)
}
