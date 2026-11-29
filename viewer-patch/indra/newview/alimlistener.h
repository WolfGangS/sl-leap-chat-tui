/**
* @file alimlistener.h
* @brief LEAP API for the IM, group and conference sessions open in the viewer
*
* $LicenseInfo:firstyear=2026&license=viewerlgpl$
* Alchemy Viewer Source Code
* Copyright (C) 2026, Alchemy Viewer Project.
*
* This library is free software; you can redistribute it and/or
* modify it under the terms of the GNU Lesser General Public
* License as published by the Free Software Foundation;
* version 2.1 of the License only.
*
* This library is distributed in the hope that it will be useful,
* but WITHOUT ANY WARRANTY; without even the implied warranty of
* MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the GNU
* Lesser General Public License for more details.
*
* You should have received a copy of the GNU Lesser General Public
* License along with this library; if not, write to the Free Software
* Foundation, Inc., 51 Franklin Street, Fifth Floor, Boston, MA  02110-1301  USA
*
* $/LicenseInfo$
*/

#ifndef AL_IMLISTENER_H
#define AL_IMLISTENER_H

#include "lazyeventapi.h"
#include "llimview.h"

#include <boost/signals2/connection.hpp>

// The "IMSessions" LEAP API: lists the IM, group and conference sessions open
// in the viewer, returns their history and sends to them. While it exists it
// posts on the "IMSessionEvents" pump:
//
//   {type: "session_added",      session: <session>}
//   {type: "session_updated",    session: <session>}
//   {type: "session_removed",    session_id}
//   {type: "session_id_updated", old_session_id, new_session_id, session: <session>}
//   {type: "message",            session_id, from, from_id, message, time}
//
// where <session> is {session_id, name, type: "im"|"group"|"conference",
// other_participant_id}. Nearby chat isn't an IM session; it has the "LLChat"
// pump and LLChatBar.
//
// getHistory returns what the session holds in memory; getTranscript reads
// the session's complete transcript from the chat log files. getFriends and
// startIM let a plugin start a new one-to-one conversation; group chats are
// started with GroupChat.startGroupChat. getAgent tells a plugin which
// account is logged in.
//
// It is a LazyEventAPI: the viewer creates it on the first request to
// "IMSessions", and only then starts watching sessions. A plugin should listen
// to "IMSessionEvents" first, then call getSessions.
class ALIMListener final : public LLEventAPI, public LLIMSessionObserver
{
public:
    static constexpr const char* EVENTS_PUMP = "IMSessionEvents";

    explicit ALIMListener(const LL::LazyEventAPIParams& params);
    ~ALIMListener() override;

    void getSessions(const LLSD& request) const;
    void getHistory(const LLSD& request) const;
    void getTranscript(const LLSD& request) const;
    void sendMessage(const LLSD& request) const;
    void getFriends(const LLSD& request) const;
    void startIM(const LLSD& request) const;
    void getAgent(const LLSD& request) const;

    // LLIMSessionObserver
    void sessionAdded(const LLUUID& session_id, const std::string& name, const LLUUID& other_participant_id, bool has_offline_msg) override;
    void sessionActivated(const LLUUID& session_id, const std::string& name, const LLUUID& other_participant_id) override;
    void sessionVoiceOrIMStarted(const LLUUID& session_id) override {}
    void sessionRemoved(const LLUUID& session_id) override;
    void sessionIDUpdated(const LLUUID& old_session_id, const LLUUID& new_session_id) override;

private:
    void onNewMessage(const LLSD& msg) const;
    void post(const LLSD& event) const;

    boost::signals2::scoped_connection mNewMsgConnection;
};

#endif // AL_IMLISTENER_H
