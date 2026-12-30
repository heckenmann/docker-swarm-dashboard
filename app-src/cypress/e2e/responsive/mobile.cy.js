import BasePage from '../../support/pageObjects/BasePage'

describe('Mobile Responsiveness Tests', () => {
  const basePage = new BasePage()
  const toggle = 'button[aria-label="Toggle navigation"]'

  it('should adapt layout for mobile viewport', () => {
    cy.viewport(375, 667) // iPhone SE size
    basePage.visitBaseUrl()
    cy.get(toggle).should('be.visible')
    cy.get(toggle).should(
      'have.attr',
      'aria-controls',
      'responsive-navbar-left responsive-navbar-right',
    )
    cy.get(toggle).click()
    cy.get('#responsive-navbar-left').should('have.class', 'show')
  })

  it('should handle orientation changes', () => {
    cy.viewport('iphone-6', 'portrait')
    basePage.visitBaseUrl()
    cy.get(toggle).should('be.visible')
    cy.viewport('iphone-6', 'landscape')
    cy.get('a[aria-label="Dashboard"]').should('exist')
  })

  it('labels every mobile action, closes after navigation and keeps the desktop preference', () => {
    cy.viewport(390, 844)
    cy.visit('/#base=http%3A%2F%2Flocalhost%3A3001%2F&showNavLabels=false')
    cy.get(toggle).click()
    cy.get('nav .navbar-collapse.show [aria-label]')
      .filter('a,button')
      .each(($action) => {
        expect($action.text().trim()).to.include($action.attr('aria-label'))
      })
    cy.get('a[aria-label="Settings"]').click()
    cy.get(toggle).should('have.attr', 'aria-expanded', 'false')
    cy.get('nav .navbar-collapse').should('not.be.visible')
    cy.contains('The mobile menu always shows labels.').should('be.visible')
    cy.get('[aria-label="Toggle navigation labels"]').should('not.be.checked')
    cy.get(toggle).click()
    cy.get('a[aria-label="Networks"]')
      .should('be.visible')
      .and('contain', 'Networks')
    cy.viewport(1440, 900)
    cy.get('a[aria-label="Networks"]')
      .should('be.visible')
      .and('not.contain', 'Networks')
  })
})
