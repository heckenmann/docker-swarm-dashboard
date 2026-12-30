import { render, screen } from '@testing-library/react'
const modTaskInfoTable = require('../../../src/components/tasks/details/TaskInfoTable')
const TaskInfoTable = modTaskInfoTable.default

jest.mock('../../../src/common/store/atoms/themeAtoms', () => ({
  currentVariantAtom: 'currentVariantAtom',
  currentVariantClassesAtom: 'currentVariantClassesAtom',
}))

jest.mock('../../../src/common/store/atoms/uiAtoms', () => ({
  localeAtom: 'localeAtom',
  timeZoneAtom: 'timeZoneAtom',
  tableSizeAtom: 'tableSizeAtom',
}))

const mockUseAtomValue = jest.fn()
const mockUseAtom = jest.fn()
jest.mock('jotai', () => ({
  atom: (v) => v,
  useAtomValue: (...args) => mockUseAtomValue(...args),
  useAtom: (...args) => mockUseAtom(...args),
  useSetAtom: (...args) => mockUseAtom(...args)[1],
}))

describe('TaskInfoTable (combined)', () => {
  beforeEach(() => {
    mockUseAtomValue.mockReset()
    mockUseAtom.mockReset()
    mockUseAtom.mockReturnValue([null, jest.fn()]) // Return array for useAtom
  })

  test('respects locale and time zone in task details across midnight', () => {
    mockUseAtomValue.mockImplementation(atom => ({ localeAtom: 'en-GB', timeZoneAtom: 'America/New_York' })[atom])
    render(<TaskInfoTable taskObj={{ ID: 'test', CreatedAt: '2026-01-01T01:00:00Z', UpdatedAt: '2026-01-01T02:00:00Z' }} />)
    expect(screen.getByText('31/12/2025, 20:00:00')).toBeInTheDocument()
    expect(screen.getByText('31/12/2025, 21:00:00')).toBeInTheDocument()
  })

  test('tableSizeAtom controls table-sm class', () => {
    // Test with 'sm' size
    mockUseAtomValue.mockImplementation((atom) => {
      switch (atom) {
        case 'currentVariantAtom':
          return 'light'
        case 'currentVariantClassesAtom':
          return 'classes'
        case 'tableSizeAtom':
          return 'sm'
        default:
          return ''
      }
    })

    const taskObj = {
      ID: 'task1',
      ServiceID: 'service1',
      ServiceName: 'test-service',
      Slot: 1,
      Status: { State: 'running' },
    }

    const { rerender, container, unmount } = render(<TaskInfoTable taskObj={taskObj} />)
    const table = container.querySelector('table')
    expect(table).toHaveClass('table-sm')

    // Test with 'lg' size - need to unmount and remount to force re-render since React.memo skips re-render
    mockUseAtomValue.mockImplementation((atom) => {
      switch (atom) {
        case 'currentVariantAtom':
          return 'light'
        case 'currentVariantClassesAtom':
          return 'classes'
        case 'tableSizeAtom':
          return 'lg'
        default:
          return ''
      }
    })

    unmount()
    const { container: container2 } = render(<TaskInfoTable taskObj={taskObj} />)
    const tableLg = container2.querySelector('table')
    expect(tableLg).toHaveClass('table-lg')
  })

  test('shouldShowSlot returns false for null', () => {
    const { shouldShowSlot } = require('../../../src/components/tasks/details/TaskInfoTable')
    expect(shouldShowSlot(null)).toBe(false)
  })

  test('shouldShowSlot returns false for empty string', () => {
    const { shouldShowSlot } = require('../../../src/components/tasks/details/TaskInfoTable')
    expect(shouldShowSlot('')).toBe(false)
  })

  test('shouldShowSlot returns false for undefined', () => {
    const { shouldShowSlot } = require('../../../src/components/tasks/details/TaskInfoTable')
    expect(shouldShowSlot(undefined)).toBe(false)
  })

  test('shouldShowSlot returns true for valid slot', () => {
    const { shouldShowSlot } = require('../../../src/components/tasks/details/TaskInfoTable')
    expect(shouldShowSlot(1)).toBe(true)
    expect(shouldShowSlot('1')).toBe(true)
  })

  test('renders task info with slot', () => {
    mockUseAtomValue.mockImplementation((atom) => {
      switch (atom) {
        case 'currentVariantAtom':
          return 'light'
        case 'currentVariantClassesAtom':
          return 'classes'
        case 'tableSizeAtom':
          return 'sm'
        default:
          return ''
      }
    })

    const taskObj = {
      ID: 'task1',
      ServiceID: 'service1',
      ServiceName: 'test-service',
      Slot: 2,
      Status: { State: 'running' },
      DesiredState: 'running',
      CreatedAt: 1234567890,
      UpdatedAt: 1234567890,
    }

    render(<TaskInfoTable taskObj={taskObj} />)
    expect(screen.getByText('Task Information')).toBeInTheDocument()
    expect(screen.getByText('2')).toBeInTheDocument()
  })

  test('renders task info without slot', () => {
    mockUseAtomValue.mockImplementation((atom) => {
      switch (atom) {
        case 'currentVariantAtom':
          return 'light'
        case 'currentVariantClassesAtom':
          return 'classes'
        case 'tableSizeAtom':
          return 'sm'
        default:
          return ''
      }
    })

    const taskObj = {
      ID: 'task1',
      ServiceID: 'service1',
      ServiceName: 'test-service',
      Status: { State: 'running' },
      DesiredState: 'running',
      CreatedAt: 1234567890,
      UpdatedAt: 1234567890,
    }

    render(<TaskInfoTable taskObj={taskObj} />)
    expect(screen.getByText('Task Information')).toBeInTheDocument()
    // Slot should not be present
    expect(screen.queryByText('Slot')).not.toBeInTheDocument()
  })
})
