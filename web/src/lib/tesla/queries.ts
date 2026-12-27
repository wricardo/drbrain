export const UPDATE_SESSION_MUTATION = `
  mutation UpdateSession($id: ID!, $displayName: String!, $ownerToken: String) {
    tesla {
      updateSession(id: $id, displayName: $displayName, ownerToken: $ownerToken) {
        id
        displayName
        mapName
      }
    }
  }
`;

export const SESSIONS_QUERY = `
  query Sessions {
    tesla {
      sessions(sort: ACTION, order: DESC) {
        sessions {
          id
          displayName
          mapName
          lastActionAt
          gameState {
            battery
            maxBattery
            score
            victory
            gameOver
            totalMoves
            resetCount
            fogEnabled
            fogRadius
            playerPos { x y }
            nearbyGrid { type visited id allowedDirections }
          }
        }
      }
    }
  }
`;

export const LOBBY_SUBSCRIPTION = `
  subscription LobbyUpdated {
    teslaLobbyUpdated {
      mapName
      battery
      maxBattery
      score
      victory
      gameOver
      totalMoves
      resetCount
      playerPos { x y }
    }
  }
`;

export const SESSION_SUBSCRIPTION = `
  subscription SessionUpdated($sessionID: ID!) {
    teslaSessionUpdated(sessionID: $sessionID) {
      battery
      maxBattery
      score
      victory
      gameOver
      totalMoves
      resetCount
      message
      mapName
      playerPos { x y }
      nearbyGrid { type visited id allowedDirections }
    }
  }
`;

export const MAPS_QUERY = `
  query Maps {
    tesla {
      maps {
        mapId
        name
        description
        gridSize
        maxBattery
        builtin
        status
        ownedByMe
      }
    }
  }
`;

export const MAP_QUERY = `
  query Map($name: String!, $password: String) {
    tesla {
      map(name: $name, password: $password) {
        name
        description
        gridSize
        maxBattery
        startingBattery
        builtin
        status
        ownedByMe
        layout
        legend { key value }
        cellConfigs { key type allowedDirections }
      }
    }
  }
`;

export const PUBLISH_MAP_MUTATION = `
  mutation PublishMap($name: String!) {
    tesla {
      publishMap(name: $name) {
        name
        description
        gridSize
        maxBattery
        startingBattery
        builtin
        status
        ownedByMe
      }
    }
  }
`;

export const CLAIM_MAP_MUTATION = `
  mutation ClaimMap($name: String!, $editKey: String!) {
    tesla {
      claimMap(name: $name, editKey: $editKey) {
        name
        description
        gridSize
        maxBattery
        startingBattery
        builtin
        status
        ownedByMe
      }
    }
  }
`;

export const CREATE_SESSION_MUTATION = `
  mutation CreateSession($mapID: String, $fogEnabled: Boolean, $fogRadius: Int, $gridPassword: String, $moveDelayMs: Int) {
    tesla {
      createSession(mapID: $mapID, fogEnabled: $fogEnabled, fogRadius: $fogRadius, gridPassword: $gridPassword, moveDelayMs: $moveDelayMs) {
        id
        mapName
        ownerToken
        generatedGridPassword
      }
    }
  }
`;

export const MOVE_MUTATION = `
  mutation Move($sessionID: ID!, $direction: Tesla_Direction!, $ownerToken: String) {
    tesla {
      move(sessionID: $sessionID, direction: $direction, ownerToken: $ownerToken) {
        success
        message
        attemptedTo { x y tileChar tileType passable }
        gameState {
          battery
          maxBattery
          score
          victory
          gameOver
          totalMoves
          resetCount
          totalParks
          message
          mapName
          fogEnabled
          fogRadius
          playerPos { x y }
          nearbyGrid { type visited id allowedDirections }
          currentMoves { fromPosition { x y } toPosition { x y } success }
          visitedParks { id visited }
        }
      }
    }
  }
`;

export const RESET_MUTATION = `
  mutation Reset($sessionID: ID!, $ownerToken: String) {
    tesla {
      reset(sessionID: $sessionID, ownerToken: $ownerToken) {
        battery
        maxBattery
        score
        victory
        gameOver
        totalMoves
        resetCount
        totalParks
        message
        mapName
        fogEnabled
        fogRadius
        playerPos { x y }
        nearbyGrid { type visited id allowedDirections }
        currentMoves { fromPosition { x y } toPosition { x y } success }
        visitedParks { id visited }
      }
    }
  }
`;

/**
 * One progress series per requested session. Every metric is requested in the
 * same document: three aliases over one query, exactly like the per-metric
 * fields on delivery's analytics reader.
 */
export const PROGRESS_QUERY = `
  query Progress($ids: [ID!], $fromMove: Int, $toMove: Int, $maxPoints: Int) {
    tesla {
      totalMoves: progressHistory(metric: TOTAL_MOVES, ids: $ids, fromMove: $fromMove, toMove: $toMove, maxPoints: $maxPoints) {
        sessionId
        points { move value }
      }
      resets: progressHistory(metric: RESETS, ids: $ids, fromMove: $fromMove, toMove: $toMove, maxPoints: $maxPoints) {
        sessionId
        points { move value }
      }
      parksSinceReset: progressHistory(metric: PARKS_SINCE_RESET, ids: $ids, fromMove: $fromMove, toMove: $toMove, maxPoints: $maxPoints) {
        sessionId
        points { move value }
      }
      movesSinceReset: progressHistory(metric: MOVES_SINCE_RESET, ids: $ids, fromMove: $fromMove, toMove: $toMove, maxPoints: $maxPoints) {
        sessionId
        points { move value }
      }
    }
  }
`;

/** Sessions for the analytics picker: the same rows the lobby lists. */
export const ANALYTICS_SESSIONS_QUERY = `
  query AnalyticsSessions {
    tesla {
      sessions(sort: ACTION, order: DESC, limit: 100) {
        sessions {
          id
          displayName
          mapName
          lastActionAt
          gameState {
            totalMoves
            resetCount
            score
            victory
            gameOver
          }
        }
      }
    }
  }
`;

export const CAN_PLAY_QUERY = `
  query CanPlaySession($id: ID!, $ownerToken: String) {
    tesla {
      canPlaySession(id: $id, ownerToken: $ownerToken)
    }
  }
`;
