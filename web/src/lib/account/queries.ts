// Global account documents. Every field selects under the `account` namespace.
const ACCOUNT_FIELDS = `handle displayName profilePublic createdAt handleChangeableAt hasPassword`;

// Account calls need an ordinary HTTP response (not SSE).
export const accountRequestContext = { fetchOptions: { headers: { Accept: 'application/json' } } };

/** A sign-in result: the bearer token, when it expires, and the player. */
const AUTH_SESSION_FIELDS = `token expiresAt user { ${ACCOUNT_FIELDS} }`;

export const ACCOUNT_QUERY = `
  query Account {
    account {
      me { ${ACCOUNT_FIELDS} }
      authProviders { id name }
    }
  }
`;

export const PROFILE_QUERY = `
  query Profile($handle: String!) {
    account {
      profile(handle: $handle) {
        handle
        displayName
        createdAt
        isMine
      }
    }
  }
`;

export const LOGOUT_MUTATION = `
  mutation Logout {
    account { logout }
  }
`;

/**
 * Username/password sign-up and sign-in. Both return a bearer token, which the
 * client stores and sends as Authorization: Bearer. They are separate documents
 * because every root field of one document runs.
 */
export const REGISTER_WITH_PASSWORD_MUTATION = `
  mutation RegisterWithPassword($handle: String!, $password: String!) {
    account { registerWithPassword(handle: $handle, password: $password) { ${AUTH_SESSION_FIELDS} } }
  }
`;

export const LOG_IN_WITH_PASSWORD_MUTATION = `
  mutation LogInWithPassword($handle: String!, $password: String!) {
    account { logInWithPassword(handle: $handle, password: $password) { ${AUTH_SESSION_FIELDS} } }
  }
`;

export const UPDATE_ACCOUNT_MUTATION = `
  mutation UpdateAccount($input: Global_AccountInput!) {
    account { updateAccount(input: $input) { ${ACCOUNT_FIELDS} } }
  }
`;

export const CHANGE_PASSWORD_MUTATION = `
  mutation ChangePassword($currentPassword: String!, $newPassword: String!) {
    account { changePassword(currentPassword: $currentPassword, newPassword: $newPassword) }
  }
`;

export const DELETE_ACCOUNT_MUTATION = `
  mutation DeleteAccount($confirmHandle: String!) {
    account { deleteAccount(confirmHandle: $confirmHandle) }
  }
`;

const ACCESS_KEY_FIELDS = `id prefix name createdAt expiresAt lastUsedAt`;

export const ACCESS_KEYS_QUERY = `
  query AccessKeys {
    account { accessKeys { ${ACCESS_KEY_FIELDS} } }
  }
`;

export const CREATE_ACCESS_KEY_MUTATION = `
  mutation CreateAccessKey($name: String!, $expiresAt: Time) {
    account { createAccessKey(name: $name, expiresAt: $expiresAt) {
      accessKey { ${ACCESS_KEY_FIELDS} }
      token
    } }
  }
`;

export const REVOKE_ACCESS_KEY_MUTATION = `
  mutation RevokeAccessKey($id: ID!) {
    account { revokeAccessKey(id: $id) }
  }
`;
