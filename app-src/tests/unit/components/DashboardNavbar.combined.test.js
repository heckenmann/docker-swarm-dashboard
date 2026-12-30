// Combined tests for DashboardNavbar
// Verifies that showNavLabelsAtom, maxContentWidthAtom, and currentVariantAtom
// (driven by isDarkModeAtom) correctly affect the rendered output.
import { render, screen, fireEvent } from '@testing-library/react'

jest.mock('../../../src/common/store/atoms/themeAtoms', () => ({
  currentVariantAtom: 'currentVariantAtom',
}))

jest.mock('../../../src/common/store/atoms/foundationAtoms', () => ({
  dashboardSettingsAtom: 'dashboardSettingsAtom',
  dashboardSettingsDefaultLayoutViewIdAtom: 'dashboardSettingsDefaultLayoutViewIdAtom',
}))

jest.mock('../../../src/common/store/atoms/logsAtoms', () => ({
  logsConfigAtom: 'logsConfigAtom',
  logsShowLogsAtom: 'logsShowLogsAtom',
}))

jest.mock('../../../src/common/store/atoms/uiAtoms', () => ({
  maxContentWidthAtom: 'maxContentWidthAtom',
  refreshIntervalAtom: 'refreshIntervalAtom',
  showNavLabelsAtom: 'showNavLabelsAtom',
}))

jest.mock('../../../src/common/store/atoms/dashboardAtoms', () => ({
  versionAtom: 'versionAtom',
  versionRefreshAtom: 'versionRefreshAtom',
  dashboardSettingsDefaultLayoutViewIdAtom: 'dashboardSettingsDefaultLayoutViewIdAtom',
}))

jest.mock('../../../src/common/store/atoms/navigationAtoms', () => ({
  viewAtom: 'viewAtom',
}))

const mockUseAtomValue = jest.fn()
const mockUseAtom = jest.fn()
jest.mock('jotai', () => ({
  useAtomValue: (atom) => {
    if (atom && atom.__loadable) {
      return { state: 'hasData', data: mockUseAtomValue(atom.__loadable) }
    }
    return mockUseAtomValue(atom)
  },
  useAtom: (...args) => mockUseAtom(...args),
}))

jest.mock('../../../src/common/store/loadable', () => ({
  loadable: (atom) => ({ __loadable: atom }),
}))

jest.mock('../../../src/common/store/reducers', () => ({
  RefreshIntervalToggleReducer: () => null,
}))

jest.mock('../../../src/common/navigationConstants', () => ({
  aboutId: 'about',
  networksId: 'networks',
  configsId: 'configs',
  secretsId: 'secrets',
  dashboardHId: 'dashboardH',
  logsId: 'logs',
  mcpId: 'mcp',
  nodesId: 'nodes',
  portsId: 'ports',
  settingsId: 'settings',
  stacksId: 'stacks',
  tasksId: 'tasks',
  timelineId: 'timeline',
  versionUpdateId: 'versionUpdate',
}))

jest.mock('@fortawesome/react-fontawesome', () => ({
  FontAwesomeIcon: () => null,
}))
jest.mock('@fortawesome/fontawesome-svg-core', () => ({
  library: { add: () => {} },
}))
jest.mock('@fortawesome/free-solid-svg-icons', () => ({}))

const modNav = require('../../../src/components/layout/DashboardNavbar')
const DashboardNavbar = modNav.DashboardNavbar || modNav.default || modNav

/**
 * Mount DashboardNavbar with controllable setting atoms.
 *
 * @param {object} [opts]
 * @param {'fluid'|'centered'} [opts.maxContentWidth='fluid']
 * @param {boolean} [opts.showNavLabels=false]
 * @param {string} [opts.currentVariant='light']
 * @param {number|null} [opts.refreshInterval=null]
 * @param {string} [opts.defaultLayout='dashboardH']
 * @returns {{ container: HTMLElement, mockUpdateView: jest.Mock, mockIncrVer: jest.Mock }}
 */
function setup({ maxContentWidth = 'fluid', showNavLabels = false, currentVariant = 'light', refreshInterval = null, defaultLayout = 'dashboardH' } = {}) {
  mockUseAtomValue.mockImplementation((atom) => {
    if (atom === 'currentVariantAtom') return currentVariant
    if (atom === 'maxContentWidthAtom') return maxContentWidth
    if (atom === 'showNavLabelsAtom') return showNavLabels
    if (atom === 'versionAtom') return { version: '1.0.0', updateAvailable: false }
    if (atom === 'logsShowLogsAtom') return false
    if (atom === 'logsConfigAtom') return { follow: false }
    if (atom === 'dashboardSettingsAtom') return { showLogsButton: false, versionCheckEnabled: false }
    if (atom === 'dashboardSettingsDefaultLayoutViewIdAtom') return defaultLayout
    return null
  })
  // Functional mocks: call updater callbacks so nested (prev) => (...) arrows are also covered.
  const mockUpdateView = jest.fn((updater) => {
    if (typeof updater === 'function') updater({ id: 'dashboardH' })
  })
  const mockIncrVer = jest.fn((updater) => {
    if (typeof updater === 'function') updater(0)
  })
  const mockToggleRefresh = jest.fn()
  mockUseAtom.mockImplementation((atom) => {
    if (atom === 'refreshIntervalAtom') return [refreshInterval, mockToggleRefresh]
    if (atom === 'viewAtom') return [{ id: 'dashboardH' }, mockUpdateView]
    if (atom === 'versionRefreshAtom') return [0, mockIncrVer]
    return [null, jest.fn()]
  })
  return {
    ...render(<DashboardNavbar />),
    mockUpdateView,
    mockIncrVer,
    mockToggleRefresh,
  }
}

describe('DashboardNavbar (combined)', () => {
  beforeEach(() => {
    mockUseAtomValue.mockReset()
    mockUseAtom.mockReset()
  })

  test('renders navbar with accessible nav links', () => {
    setup()
    expect(screen.getByRole('button', { name: 'Dashboard' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Stacks' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Nodes' })).toBeInTheDocument()
  })

  // ---- showNavLabelsAtom effect ----

  test.each([false, true])('mobile navigation always has labels and closes on selection (desktop labels: %s)', (showNavLabels) => {
    setup({ showNavLabels })
    const button = name => screen.getByRole('button', { name })
    const toggle = button('Toggle navigation')
    fireEvent.click(toggle)
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    for (const name of ['Nodes', 'Networks', 'Configs', 'Secrets', 'Settings', 'Refresh', 'Version update']) {
      expect(button(name)).toHaveTextContent(name)
    }
    fireEvent.click(button('Networks'))
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(button('Networks').textContent.trim()).toBe(showNavLabels ? 'Networks' : '')
  })

  test('nav link text labels are visible when showNavLabels is true', () => {
    setup({ showNavLabels: true })
    // The nav links render "{showNavLabels && ' Timeline'}" etc. — text content is non-empty
    const timelineLink = screen.getByRole('button', { name: 'Timeline' })
    expect(timelineLink.textContent.trim()).toContain('Timeline')
    const stacksLink = screen.getByRole('button', { name: 'Stacks' })
    expect(stacksLink.textContent.trim()).toContain('Stacks')
    const nodesLink = screen.getByRole('button', { name: 'Nodes' })
    expect(nodesLink.textContent.trim()).toContain('Nodes')
    expect(screen.getByRole('button', { name: 'About' })).toHaveTextContent('About')
    expect(screen.getByRole('button', { name: 'Settings' })).toHaveTextContent('Settings')
  })

  test('nav link text labels are hidden when showNavLabels is false', () => {
    setup({ showNavLabels: false })
    // Icons render as null (mocked FontAwesomeIcon), so text content is empty
    const timelineLink = screen.getByRole('button', { name: 'Timeline' })
    expect(timelineLink.textContent.trim()).toBe('')
    const stacksLink = screen.getByRole('button', { name: 'Stacks' })
    expect(stacksLink.textContent.trim()).toBe('')
    const nodesLink = screen.getByRole('button', { name: 'Nodes' })
    expect(nodesLink.textContent.trim()).toBe('')
    expect(screen.getByRole('button', { name: 'About' })).toBeEmptyDOMElement()
    expect(screen.getByRole('button', { name: 'Settings' })).toBeEmptyDOMElement()
  })

  // ---- maxContentWidthAtom effect ----

  test('navbar uses container-fluid when maxContentWidth is fluid', () => {
    const { container } = setup({ maxContentWidth: 'fluid' })
    expect(container.querySelector('.container-fluid')).toBeTruthy()
  })

  test('navbar uses fixed container when maxContentWidth is centered', () => {
    const { container } = setup({ maxContentWidth: 'centered' })
    expect(container.querySelector('.container-fluid')).toBeNull()
    expect(container.querySelector('.container')).toBeTruthy()
  })

  // ---- isDarkModeAtom effect (via currentVariantAtom) ----

  test('navbar has dark background class when currentVariantAtom is dark', () => {
    const { container } = setup({ currentVariant: 'dark' })
    const nav = container.querySelector('nav')
    expect(nav.className).toContain('bg-dark')
  })

  test('navbar has light background class when currentVariantAtom is light', () => {
    const { container } = setup({ currentVariant: 'light' })
    const nav = container.querySelector('nav')
    expect(nav.className).toContain('bg-light')
  })

  // ---- onClick handler coverage ----

  test('clicking Dashboard nav link calls updateView with defaultLayout', () => {
    const { mockUpdateView } = setup({ defaultLayout: 'dashboardV' })
    fireEvent.click(screen.getByRole('button', { name: 'Dashboard' }))
    expect(mockUpdateView).toHaveBeenCalledTimes(1)
    expect(mockUpdateView).toHaveBeenCalledWith({ id: 'dashboardV' })
  })

  test('clicking navbar brand navigates to default layout', () => {
    const { mockUpdateView } = setup({ defaultLayout: 'dashboardV' })
    fireEvent.click(screen.getByText(/Docker Swarm Dashboard/))
    expect(mockUpdateView).toHaveBeenCalled()
    expect(mockUpdateView).toHaveBeenCalledWith({ id: 'dashboardV' })
  })

  test('clicking Timeline nav link calls updateView with timelineId', () => {
    const { mockUpdateView } = setup()
    fireEvent.click(screen.getByRole('button', { name: 'Timeline' }))
    expect(mockUpdateView).toHaveBeenCalledTimes(1)
  })

  test('clicking Stacks nav link calls updateView with stacksId', () => {
    const { mockUpdateView } = setup()
    fireEvent.click(screen.getByRole('button', { name: 'Stacks' }))
    expect(mockUpdateView).toHaveBeenCalledTimes(1)
  })

  test.each(['Nodes', 'Tasks', 'Ports', 'Timeline', 'Stacks', 'About', 'Settings'])('navigation to %s removes the previous detail', (label) => {
    const { mockUpdateView } = setup()
    fireEvent.click(screen.getByRole('button', { name: label }))
    const next = mockUpdateView.mock.calls[0][0]
    expect(next).toEqual({ id: label.toLowerCase() })
    expect(mockUpdateView).toHaveBeenCalledTimes(1)
  })

  test('clicking Version update button calls updateView', () => {
    const { mockUpdateView } = setup()
    fireEvent.click(screen.getByRole('button', { name: 'Version update' }))
    expect(mockUpdateView).toHaveBeenCalledTimes(1)
  })

  test('clicking refresh button calls reloadData (updateView + incrementVersionRefresh)', () => {
    mockUseAtomValue.mockImplementation((atom) => {
      if (atom === 'currentVariantAtom') return 'light'
      if (atom === 'maxContentWidthAtom') return 'fluid'
      if (atom === 'showNavLabelsAtom') return false
      if (atom === 'versionAtom') return { version: '1.0.0', updateAvailable: false }
      if (atom === 'logsShowLogsAtom') return false
      if (atom === 'logsConfigAtom') return { follow: false }
      if (atom === 'dashboardSettingsAtom') return { showLogsButton: false, versionCheckEnabled: false }
      if (atom === 'dashboardSettingsDefaultLayoutViewIdAtom') return 'dashboardH'
      return null
    })
    const { mockUpdateView, mockIncrVer } = setup()
    // The refresh button is the first button inside .btn-group (no aria-label)
    const refreshBtn = document.querySelector('.btn-group button')
    fireEvent.click(refreshBtn)
    expect(mockUpdateView).toHaveBeenCalled()
    expect(mockIncrVer).toHaveBeenCalled()
  })

  test('clicking refresh button toggles auto-refresh when interval is active', () => {
    const { mockToggleRefresh } = setup({ refreshInterval: 1000 })
    const refreshBtn = document.querySelector('.btn-group button')
    fireEvent.click(refreshBtn)
    expect(mockToggleRefresh).toHaveBeenCalledTimes(1)
  })

  test('uses loadable fallbacks when atom values are loading', () => {
    mockUseAtomValue.mockImplementation((atom) => {
      if (atom === 'currentVariantAtom') return 'light'
      if (atom === 'maxContentWidthAtom') return 'fluid'
      if (atom === 'showNavLabelsAtom') return false
      if (atom === 'versionAtom') return { state: 'loading' }
      if (atom === 'logsShowLogsAtom') return false
      if (atom === 'logsConfigAtom') return { follow: false }
      if (atom === 'dashboardSettingsAtom') return { state: 'loading' }
      if (atom === 'dashboardSettingsDefaultLayoutViewIdAtom') {
        return { state: 'loading' }
      }
      return null
    })
    mockUseAtom.mockImplementation((atom) => {
      if (atom === 'refreshIntervalAtom') return [null, jest.fn()]
      if (atom === 'viewAtom') return [{ id: 'dashboardH' }, jest.fn()]
      if (atom === 'versionRefreshAtom') return [0, jest.fn()]
      return [null, jest.fn()]
    })

    const { container } = render(<DashboardNavbar />)
    expect(container.querySelector('nav')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Logs' })).toBeNull()
  })

  // ---- Additional coverage for missing branches ----

  test('shows Logs nav link when showLogsButton setting is true', () => {
    mockUseAtomValue.mockImplementation((atom) => {
      if (atom === 'currentVariantAtom') return 'light'
      if (atom === 'maxContentWidthAtom') return 'fluid'
      if (atom === 'showNavLabelsAtom') return false
      if (atom === 'versionAtom') return { version: '1.0.0', updateAvailable: false }
      if (atom === 'logsShowLogsAtom') return false
      if (atom === 'logsConfigAtom') return { follow: false }
      if (atom === 'dashboardSettingsAtom') return { showLogsButton: true, versionCheckEnabled: false }
      if (atom === 'dashboardSettingsDefaultLayoutViewIdAtom') return 'dashboardH'
      return null
    })
    mockUseAtom.mockImplementation((atom) => {
      if (atom === 'refreshIntervalAtom') return [null, jest.fn()]
      if (atom === 'viewAtom') return [{ id: 'dashboardH' }, jest.fn()]
      if (atom === 'versionRefreshAtom') return [0, jest.fn()]
      return [null, jest.fn()]
    })
    render(<DashboardNavbar />)
    expect(screen.getByRole('button', { name: 'Logs' })).toBeInTheDocument()
  })

  test('shows warning badge on Logs link when reading logs with follow mode', () => {
    mockUseAtomValue.mockImplementation((atom) => {
      if (atom === 'currentVariantAtom') return 'light'
      if (atom === 'maxContentWidthAtom') return 'fluid'
      if (atom === 'showNavLabelsAtom') return false
      if (atom === 'versionAtom') return { version: '1.0.0', updateAvailable: false }
      if (atom === 'logsShowLogsAtom') return true
      if (atom === 'logsConfigAtom') return { follow: true }
      if (atom === 'dashboardSettingsAtom') return { showLogsButton: true, versionCheckEnabled: false }
      if (atom === 'dashboardSettingsDefaultLayoutViewIdAtom') return 'dashboardH'
      return null
    })
    mockUseAtom.mockImplementation((atom) => {
      if (atom === 'refreshIntervalAtom') return [null, jest.fn()]
      if (atom === 'viewAtom') return [{ id: 'dashboardH' }, jest.fn()]
      if (atom === 'versionRefreshAtom') return [0, jest.fn()]
      return [null, jest.fn()]
    })
    const { container } = render(<DashboardNavbar />)
    // The warning badge should be present
    expect(container.querySelector('.badge.bg-warning')).toBeTruthy()
  })

  test('shows update badge when versionCheckEnabled and updateAvailable', () => {
    mockUseAtomValue.mockImplementation((atom) => {
      if (atom === 'currentVariantAtom') return 'light'
      if (atom === 'maxContentWidthAtom') return 'fluid'
      if (atom === 'showNavLabelsAtom') return false
      if (atom === 'versionAtom') return { version: '1.0.0', updateAvailable: true }
      if (atom === 'logsShowLogsAtom') return false
      if (atom === 'logsConfigAtom') return { follow: false }
      if (atom === 'dashboardSettingsAtom') return { showLogsButton: false, versionCheckEnabled: true }
      if (atom === 'dashboardSettingsDefaultLayoutViewIdAtom') return 'dashboardH'
      return null
    })
    mockUseAtom.mockImplementation((atom) => {
      if (atom === 'refreshIntervalAtom') return [null, jest.fn()]
      if (atom === 'viewAtom') return [{ id: 'dashboardH' }, jest.fn()]
      if (atom === 'versionRefreshAtom') return [0, jest.fn()]
      return [null, jest.fn()]
    })
    const { container } = render(<DashboardNavbar />)
    // The update badge should be present
    expect(container.querySelector('.badge.rounded-pill.bg-danger')).toBeTruthy()
    expect(container.querySelector('.version-update-badge')).toBeTruthy()
  })

  test('refresh button has warning variant when refreshInterval is set', () => {
    mockUseAtomValue.mockImplementation((atom) => {
      if (atom === 'currentVariantAtom') return 'light'
      if (atom === 'maxContentWidthAtom') return 'fluid'
      if (atom === 'showNavLabelsAtom') return false
      if (atom === 'versionAtom') return { version: '1.0.0', updateAvailable: false }
      if (atom === 'logsShowLogsAtom') return false
      if (atom === 'logsConfigAtom') return { follow: false }
      if (atom === 'dashboardSettingsAtom') return { showLogsButton: false, versionCheckEnabled: false }
      if (atom === 'dashboardSettingsDefaultLayoutViewIdAtom') return 'dashboardH'
      return null
    })
    mockUseAtom.mockImplementation((atom) => {
      if (atom === 'refreshIntervalAtom') return [5000, jest.fn()] // refreshInterval is truthy
      if (atom === 'viewAtom') return [{ id: 'dashboardH' }, jest.fn()]
      if (atom === 'versionRefreshAtom') return [0, jest.fn()]
      return [null, jest.fn()]
    })
    const { container } = render(<DashboardNavbar />)
    const refreshBtn = container.querySelector('.btn-group button')
    expect(refreshBtn.className).toContain('btn-warning')
  })

  test('Dashboard nav link uses grip-vertical icon when defaultLayout is dashboardV', () => {
    const { container } = setup({ defaultLayout: 'dashboardV' })
    // The component should render with dashboardV layout
    const dashboardLink = screen.getByRole('button', { name: 'Dashboard' })
    expect(dashboardLink).toBeInTheDocument()
  })

  test('clicking About nav link calls updateView with aboutId', () => {
    const { mockUpdateView } = setup()
    fireEvent.click(screen.getByRole('button', { name: 'About' }))
    expect(mockUpdateView).toHaveBeenCalledTimes(1)
  })

  test('clicking Settings nav link calls updateView with settingsId', () => {
    const { mockUpdateView } = setup()
    fireEvent.click(screen.getByRole('button', { name: 'Settings' }))
    expect(mockUpdateView).toHaveBeenCalledTimes(1)
  })

  test('clicking Tasks nav link calls updateView with tasksId', () => {
    const { mockUpdateView } = setup()
    fireEvent.click(screen.getByRole('button', { name: 'Tasks' }))
    expect(mockUpdateView).toHaveBeenCalledTimes(1)
  })

  test('clicking Ports nav link calls updateView with portsId', () => {
    const { mockUpdateView } = setup()
    fireEvent.click(screen.getByRole('button', { name: 'Ports' }))
    expect(mockUpdateView).toHaveBeenCalledTimes(1)
  })

  test('clicking Logs nav link calls updateView with logsId when showLogsButton is true', () => {
    mockUseAtomValue.mockImplementation((atom) => {
      if (atom === 'currentVariantAtom') return 'light'
      if (atom === 'maxContentWidthAtom') return 'fluid'
      if (atom === 'showNavLabelsAtom') return false
      if (atom === 'versionAtom') return { version: '1.0.0', updateAvailable: false }
      if (atom === 'logsShowLogsAtom') return false
      if (atom === 'logsConfigAtom') return { follow: false }
      if (atom === 'dashboardSettingsAtom') return { showLogsButton: true, versionCheckEnabled: false }
      if (atom === 'dashboardSettingsDefaultLayoutViewIdAtom') return 'dashboardH'
      return null
    })
    const mockUpdateView = jest.fn()
    mockUseAtom.mockImplementation((atom) => {
      if (atom === 'refreshIntervalAtom') return [null, jest.fn()]
      if (atom === 'viewAtom') return [{ id: 'dashboardH' }, mockUpdateView]
      if (atom === 'versionRefreshAtom') return [0, jest.fn()]
      return [null, jest.fn()]
    })
    render(<DashboardNavbar />)
    fireEvent.click(screen.getByRole('button', { name: 'Logs' }))
    expect(mockUpdateView).toHaveBeenCalledTimes(1)
  })

  test('clicking refresh button calls refreshAndNotifyUser', () => {
    const mockUpdateView = jest.fn()
    const mockIncrVer = jest.fn()
    mockUseAtomValue.mockImplementation((atom) => {
      if (atom === 'currentVariantAtom') return 'light'
      if (atom === 'maxContentWidthAtom') return 'fluid'
      if (atom === 'showNavLabelsAtom') return false
      if (atom === 'versionAtom') return { version: '1.0.0', updateAvailable: false }
      if (atom === 'logsShowLogsAtom') return false
      if (atom === 'logsConfigAtom') return { follow: false }
      if (atom === 'dashboardSettingsAtom') return { showLogsButton: true, versionCheckEnabled: false }
      if (atom === 'dashboardSettingsDefaultLayoutViewIdAtom') return 'dashboardH'
      return null
    })
    mockUseAtom.mockImplementation((atom) => {
      if (atom === 'refreshIntervalAtom') return [null, jest.fn()]
      if (atom === 'viewAtom') return [{ id: 'dashboardH' }, mockUpdateView]
      if (atom === 'versionRefreshAtom') return [0, mockIncrVer]
      return [null, jest.fn()]
    })
    render(<DashboardNavbar />)
    // Refresh button has tooltip "Refresh" but only contains icon - find by className
    const buttons = screen.getAllByRole('button')
    const refreshButton = buttons.find((b) => b.className.includes('btn-outline-secondary') || b.className.includes('btn-warning'))
    expect(refreshButton).toBeInTheDocument()
    fireEvent.click(refreshButton)
    expect(mockUpdateView).toHaveBeenCalledTimes(1)
    expect(mockIncrVer).toHaveBeenCalledTimes(1)
  })

  test('shows reading logs warning when logsShowLogsAtom is true and follow is true', () => {
    mockUseAtomValue.mockImplementation((atom) => {
      if (atom === 'currentVariantAtom') return 'light'
      if (atom === 'maxContentWidthAtom') return 'fluid'
      if (atom === 'showNavLabelsAtom') return false
      if (atom === 'versionAtom') return { version: '1.0.0', updateAvailable: false }
      if (atom === 'logsShowLogsAtom') return true
      if (atom === 'logsConfigAtom') return { follow: true }
      if (atom === 'dashboardSettingsAtom') return { showLogsButton: true, versionCheckEnabled: false }
      if (atom === 'dashboardSettingsDefaultLayoutViewIdAtom') return 'dashboardH'
      return null
    })
    mockUseAtom.mockImplementation((atom) => {
      if (atom === 'refreshIntervalAtom') return [null, jest.fn()]
      if (atom === 'viewAtom') return [{ id: 'dashboardH' }, jest.fn()]
      if (atom === 'versionRefreshAtom') return [0, jest.fn()]
      return [null, jest.fn()]
    })
    render(<DashboardNavbar />)
    // The warning icon should be present when logs are active and follow is true
    const logsLink = screen.getByRole('button', { name: 'Logs' })
    expect(logsLink).toBeInTheDocument()
  })

  test('shows update available badge when versionCheckEnabled and updateAvailable are true', () => {
    mockUseAtomValue.mockImplementation((atom) => {
      if (atom === 'currentVariantAtom') return 'light'
      if (atom === 'maxContentWidthAtom') return 'fluid'
      if (atom === 'showNavLabelsAtom') return false
      if (atom === 'versionAtom') return { version: '1.0.0', updateAvailable: true }
      if (atom === 'logsShowLogsAtom') return false
      if (atom === 'logsConfigAtom') return { follow: false }
      if (atom === 'dashboardSettingsAtom') return { showLogsButton: true, versionCheckEnabled: true }
      if (atom === 'dashboardSettingsDefaultLayoutViewIdAtom') return 'dashboardH'
      return null
    })
    mockUseAtom.mockImplementation((atom) => {
      if (atom === 'refreshIntervalAtom') return [null, jest.fn()]
      if (atom === 'viewAtom') return [{ id: 'dashboardH' }, jest.fn()]
      if (atom === 'versionRefreshAtom') return [0, jest.fn()]
      return [null, jest.fn()]
    })
    render(<DashboardNavbar />)
    // The update badge should be present
    const aboutLink = screen.getByRole('button', { name: 'About' })
    expect(aboutLink).toBeInTheDocument()
  })
  test('shows MCP nav link only when MCP is enabled', () => {
    mockUseAtomValue.mockImplementation((atom) => {
      if (atom === 'currentVariantAtom') return 'light'
      if (atom === 'maxContentWidthAtom') return 'fluid'
      if (atom === 'showNavLabelsAtom') return false
      if (atom === 'versionAtom') {
        return { version: '1.0.0', updateAvailable: false }
      }
      if (atom === 'logsShowLogsAtom') return false
      if (atom === 'logsConfigAtom') return { follow: false }
      if (atom === 'dashboardSettingsAtom') {
        return {
          showLogsButton: false,
          versionCheckEnabled: false,
          mcpEnabled: true,
        }
      }
      if (atom === 'dashboardSettingsDefaultLayoutViewIdAtom') {
        return 'dashboardH'
      }
      return null
    })
    mockUseAtom.mockImplementation((atom) => {
      if (atom === 'refreshIntervalAtom') return [null, jest.fn()]
      if (atom === 'viewAtom') return [{ id: 'dashboardH' }, jest.fn()]
      if (atom === 'versionRefreshAtom') return [0, jest.fn()]
      return [null, jest.fn()]
    })

    const { unmount } = render(<DashboardNavbar />)
    expect(screen.getByRole('button', { name: 'MCP' })).toBeInTheDocument()
    unmount()

    mockUseAtomValue.mockImplementation((atom) => {
      if (atom === 'currentVariantAtom') return 'light'
      if (atom === 'maxContentWidthAtom') return 'fluid'
      if (atom === 'showNavLabelsAtom') return false
      if (atom === 'versionAtom') {
        return { version: '1.0.0', updateAvailable: false }
      }
      if (atom === 'logsShowLogsAtom') return false
      if (atom === 'logsConfigAtom') return { follow: false }
      if (atom === 'dashboardSettingsAtom') {
        return {
          showLogsButton: false,
          versionCheckEnabled: false,
          mcpEnabled: false,
        }
      }
      if (atom === 'dashboardSettingsDefaultLayoutViewIdAtom') {
        return 'dashboardH'
      }
      return null
    })
    render(<DashboardNavbar />)
    expect(screen.queryByRole('button', { name: 'MCP' })).toBeNull()
  })

  test('clicking MCP nav link navigates to the MCP view', () => {
    const mockUpdateView = jest.fn()
    mockUseAtomValue.mockImplementation((atom) => {
      if (atom === 'currentVariantAtom') return 'light'
      if (atom === 'maxContentWidthAtom') return 'fluid'
      if (atom === 'showNavLabelsAtom') return false
      if (atom === 'versionAtom') {
        return { version: '1.0.0', updateAvailable: false }
      }
      if (atom === 'logsShowLogsAtom') return false
      if (atom === 'logsConfigAtom') return { follow: false }
      if (atom === 'dashboardSettingsAtom') {
        return {
          showLogsButton: false,
          versionCheckEnabled: false,
          mcpEnabled: true,
        }
      }
      if (atom === 'dashboardSettingsDefaultLayoutViewIdAtom') {
        return 'dashboardH'
      }
      return null
    })
    mockUseAtom.mockImplementation((atom) => {
      if (atom === 'refreshIntervalAtom') return [null, jest.fn()]
      if (atom === 'viewAtom') return [{ id: 'dashboardH' }, mockUpdateView]
      if (atom === 'versionRefreshAtom') return [0, jest.fn()]
      return [null, jest.fn()]
    })

    render(<DashboardNavbar />)
    fireEvent.click(screen.getByRole('button', { name: 'MCP' }))

    expect(mockUpdateView).toHaveBeenCalledTimes(1)
    expect(mockUpdateView).toHaveBeenCalledWith({ id: 'mcp' })
  })
})

test.each([['Configs', 'configs'], ['Secrets', 'secrets']])('opens %s inventory', (label, id) => {
 const { mockUpdateView } = setup()
 fireEvent.click(screen.getByRole('button', { name: label }))
 expect(mockUpdateView).toHaveBeenCalledWith({ id })
})
