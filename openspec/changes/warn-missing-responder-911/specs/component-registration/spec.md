# component-registration delta

## ADDED Requirements

### Requirement: A registration can name the responders a configuration turns on

`component.Registration` SHALL take an optional function that answers, for a raw configuration, which factories an
instance sends requests to because a configuration key is true, each with that key. `Registry.Declare` and the declaration
the registry keeps at admission SHALL carry the same answer. A registration without the function SHALL declare none. An
error from the function SHALL be treated as an error from the port declarer.

#### Scenario: Offline and admitted declarations agree

- **WHEN** a factory whose function names one responder is declared with `Declare` and admitted with `CreateComponent`
  under one configuration
- **THEN** both declarations carry that responder and its key, and a caller that changes a snapshot's list does not
  change the next snapshot's (`TestDeclarationCarriesEnabledResponders`)

#### Scenario: No function

- **WHEN** a factory registers without the function
- **THEN** it registers, is declared and is admitted as before, with no responders
  (`TestDeclarationCarriesEnabledResponders`)

#### Scenario: The function fails

- **WHEN** the function returns an error
- **THEN** `Declare` and `CreateComponent` refuse the instance with that error
  (`TestEnabledRespondersErrorRefusesTheInstance`)
