import React from 'react'
import PropTypes from 'prop-types'
import { useAtomValue } from 'jotai'
import { Table } from 'react-bootstrap'
import { currentVariantClassesAtom } from '../../../common/store/atoms/themeAtoms'
import { tableSizeAtom } from '../../../common/store/atoms/uiAtoms'
import { useDateTimeFormat } from '../../../common/hooks/useDateTimeFormat'
import EntityName from '../../shared/names/EntityName'
import ServiceStatusBadge from '../../services/ServiceStatusBadge'

import MetricCard from '../../shared/MetricCard.jsx'

/**
 * Determines if slot information should be displayed
 * Extracted for better testability
 *
 * @param {*} slot - The slot value to check
 */
export function shouldShowSlot(slot) {
  return slot !== null && slot !== undefined && slot !== ''
}

/**
 * Displays a summary table with core task properties (service, node, state,
 * desired state, slot, timestamps).
 * @param {object} props
 * @param {object} props.taskObj - The raw task object
 */
const TaskInfoTable = React.memo(function TaskInfoTable({ taskObj }) {
  const currentVariantClasses = useAtomValue(currentVariantClassesAtom)
  const tableSize = useAtomValue(tableSizeAtom)
  const formatDateTime = useDateTimeFormat()

  if (!taskObj) return null

  return (
    <MetricCard
      title="Task Information"
      icon="info-circle"
      className="mb-3"
      noBody={true}
    >
      <Table
        size={tableSize}
        bordered
        className={`mb-0 ${currentVariantClasses}`}
      >
        <tbody>
          <tr>
            <td>
              <strong>Service</strong>
            </td>
            <td>
              <div className="d-flex align-items-center">
                <EntityName
                  name={taskObj.ServiceName || taskObj.ServiceID}
                  id={taskObj.ServiceID}
                  entityType="service"
                />
                {taskObj.ServiceName && taskObj.ServiceID && (
                  <small className="text-muted ms-2">
                    ({taskObj.ServiceID})
                  </small>
                )}
              </div>
            </td>
          </tr>
          <tr>
            <td>
              <strong>Node</strong>
            </td>
            <td>
              <div className="d-flex align-items-center">
                <EntityName
                  name={taskObj.NodeName || taskObj.NodeID}
                  id={taskObj.NodeID}
                  entityType="node"
                  showFilter={false}
                />
                {taskObj.NodeName && taskObj.NodeID && (
                  <small className="text-muted ms-2">({taskObj.NodeID})</small>
                )}
              </div>
            </td>
          </tr>
          <tr>
            <td>
              <strong>State</strong>
            </td>
            <td>
              <ServiceStatusBadge
                id={taskObj.ID}
                serviceState={taskObj.Status?.State}
              />
            </td>
          </tr>
          <tr>
            <td>
              <strong>Desired State</strong>
            </td>
            <td>{taskObj.DesiredState}</td>
          </tr>
          {shouldShowSlot(taskObj.Slot) && (
            <tr>
              <td>
                <strong>Slot</strong>
              </td>
              <td>{taskObj.Slot}</td>
            </tr>
          )}
          <tr>
            <td>
              <strong>Created</strong>
            </td>
            <td>{formatDateTime(taskObj.CreatedAt)}</td>
          </tr>
          <tr>
            <td>
              <strong>Updated</strong>
            </td>
            <td>{formatDateTime(taskObj.UpdatedAt)}</td>
          </tr>
        </tbody>
      </Table>
    </MetricCard>
  )
})

TaskInfoTable.propTypes = {
  taskObj: PropTypes.object.isRequired,
}

export default TaskInfoTable
