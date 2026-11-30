package app

import "net/http"

func (a *App) handleRoomUsage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	roomID := r.PathValue("id")
	if _, err := a.rdb.Rooms().Get(ctx, roomID); err != nil {
		writeDomainError(w, err)
		return
	}
	summary, err := a.rdb.Usage().Summarize(ctx, roomID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

func (a *App) handleUsage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	summary, err := a.rdb.Usage().Summarize(ctx, "")
	if err != nil {
		writeDomainError(w, err)
		return
	}
	if len(summary.ByRoom) > 0 {
		rooms, err := a.rdb.Rooms().List(ctx)
		if err != nil {
			writeDomainError(w, err)
			return
		}
		titles := make(map[string]string, len(rooms))
		for _, room := range rooms {
			titles[room.ID] = room.Title
		}
		for i := range summary.ByRoom {
			summary.ByRoom[i].RoomTitle = titles[summary.ByRoom[i].RoomID]
		}
	}
	writeJSON(w, http.StatusOK, summary)
}
