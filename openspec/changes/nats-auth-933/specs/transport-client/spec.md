# Delta: transport-client

## ADDED Requirements

### Requirement: The client can authenticate in each supported way

`natsclient` SHALL offer options to connect with a credentials file, an NKey seed file, a token, and a TLS configuration
that can hold a CA and a client certificate, beside the user name and password option. A client given a TLS configuration
SHALL NOT connect to a server that does not offer TLS. A client given none of them SHALL connect as it did before.

#### Scenario: A server that requires one way

- **WHEN** a server requires a credentials file, an NKey, a token, or a client certificate signed by its CA
- **THEN** a client created with the matching option connects, and one created without it does not

#### Scenario: TLS asked of a server without it

- **WHEN** a client created with a TLS configuration connects to a server that offers no TLS
- **THEN** `Connect` returns an error

#### Scenario: A renewed credentials file

- **WHEN** the credentials file is replaced with a renewed one before the old one expires, and the server then ends the
  connection
- **THEN** the client reconnects with the renewed one

### Requirement: Conflicting authentication is refused at construction

`NewClient` SHALL return an invalid-class error that names both ways when it is given two of: a credentials file, an NKey
seed file, a token, a user name and password, and user information in the URL of any server in its list. A TLS
configuration conflicts with none of them. User information in a server URL with a user name and password SHALL NOT be
refused.

#### Scenario: A token and a credentials file

- **WHEN** `NewClient` is given a token and a credentials file
- **THEN** it returns an invalid-class error naming both, and nothing is dialled

#### Scenario: A login in the URL and a token

- **WHEN** `NewClient` is given `nats://user:password@host:4222` and a token
- **THEN** it returns an invalid-class error naming the server URL's login and the token

#### Scenario: A login on a later server

- **WHEN** `NewClient` is given `nats://a:4222,nats://user:password@b:4222` and a credentials file
- **THEN** it returns an invalid-class error naming the server URL's login and the credentials file

#### Scenario: A login in the URL and a user name and password

- **WHEN** a client is created with a user name and password and a URL whose own login the server accepts
- **THEN** it connects, as it did before

#### Scenario: A client certificate and a token

- **WHEN** a server requires a client certificate and a token, and the client is given both
- **THEN** it connects

### Requirement: Unusable authentication is refused at construction

`NewClient` SHALL return an invalid-class error when it is given an empty path, an empty token or a nil TLS
configuration, or a credentials or seed file that it cannot read or that holds no usable key.

#### Scenario: A missing seed file

- **WHEN** `NewClient` is given the path of an NKey seed file that does not exist
- **THEN** it returns an invalid-class error naming the path, and nothing is dialled

### Requirement: Authentication secrets are not shown

No log line the client writes and no error that `NewClient` or `Connect` returns SHALL hold any part of a token, a
password, a seed, or the content of a credentials file. An error about a file SHALL name its path.

#### Scenario: A server refuses the login

- **WHEN** `Connect` fails because the server refuses the token, the NKey or the credentials file
- **THEN** neither the error nor the log holds any part of the secret

#### Scenario: A file with the wrong content

- **WHEN** `NewClient` is given a credentials file that holds no key
- **THEN** the error names the path and holds none of the content
