extends SceneTree

func _initialize() -> void:
	call_deferred("_run")

func _run() -> void:
	var game: Variant = load("res://main.tscn").instantiate()
	root.add_child(game)
	await process_frame
	var crypto := Crypto.new()
	var guest := {"login": "pepel_smooth_test_" + crypto.generate_random_bytes(10).hex_encode(), "password": crypto.generate_random_bytes(24).hex_encode()}
	var headers: Array[String] = []
	var registration: Dictionary = await game._request("POST", "/api/v1/pepelny-predel/auth/register", JSON.stringify(guest), headers)
	if not registration.has("access_token"):
		push_error("registration failed")
		quit(1)
		return
	game.access = str(registration["access_token"])
	game.bot_match = true
	await game._join_match()
	var started := Time.get_ticks_msec()
	while not game.match_ready or game.network_tick == 0 or game.landing_seconds > 0:
		await process_frame
		if Time.get_ticks_msec() - started > 45000:
			push_error("match timeout")
			quit(1)
			return
	var key := InputEventKey.new()
	key.keycode = KEY_W
	key.pressed = true
	Input.parse_input_event(key)
	for frame in 4:
		await process_frame
	var move_started := Time.get_ticks_msec()
	var last_frame := Time.get_ticks_usec()
	var last_position: Vector3 = game.predicted_position
	var last_display: Vector3 = game.players[game.local_slot].position
	var last_camera: Vector3 = game.camera.position
	var last_tick: int = game.network_tick
	var frame_times := PackedFloat32Array()
	var applied_snapshots := 0
	var reverse_count := 0
	var max_reverse := 0.0
	var max_display_step := 0.0
	var max_camera_step := 0.0
	var printed_events := 0
	while Time.get_ticks_msec() - move_started < 10000:
		await process_frame
		var now := Time.get_ticks_usec()
		frame_times.append(float(now - last_frame) / 1000.0)
		last_frame = now
		if frame_times[-1] > 50.0:
			var active_fx := 0
			for effect in game.spell_fx:
				if effect.visible:
					active_fx += 1
			print("FRAME_HITCH ms=", frame_times[-1], " process_ms=", Performance.get_monitor(Performance.TIME_PROCESS) * 1000.0, " physics_ms=", Performance.get_monitor(Performance.TIME_PHYSICS_PROCESS) * 1000.0, " active_fx=", active_fx, " tick_gap=", game.network_tick - last_tick)
		var step: Vector3 = game.predicted_position - last_position
		var direction: Vector2 = game._movement_direction()
		var forward := step.dot(Vector3(direction.x, 0, direction.y))
		var display_step: float = game.players[game.local_slot].position.distance_to(last_display)
		var camera_step: float = game.camera.position.distance_to(last_camera)
		if printed_events < 12 and (forward < -0.01 or display_step > 0.2):
			print("JERK time_ms=", Time.get_ticks_msec() - move_started, " frame_ms=", frame_times[-1], " forward=", forward, " display_step=", display_step, " camera_step=", camera_step, " tick_gap=", game.network_tick - last_tick, " ack=", game.last_ack, " position=", game.predicted_position)
			printed_events += 1
		if forward < -0.01:
			reverse_count += 1
			max_reverse = maxf(max_reverse, -forward)
		max_display_step = maxf(max_display_step, display_step)
		max_camera_step = maxf(max_camera_step, camera_step)
		if game.network_tick != last_tick:
			applied_snapshots += 1
			last_tick = game.network_tick
		last_position = game.predicted_position
		last_display = game.players[game.local_slot].position
		last_camera = game.camera.position
	frame_times.sort()
	var p95 := frame_times[int(float(frame_times.size() - 1) * 0.95)]
	print("SMOOTH_METRICS applied_snapshots=", applied_snapshots, " udp_down_loss_pct=", game.down_loss_percent, " udp_up_loss_pct=", game.up_loss_percent, " frame_p95_ms=", p95, " frame_max_ms=", frame_times[-1], " reverse_count=", reverse_count, " max_reverse=", max_reverse, " max_display_step=", max_display_step, " max_camera_step=", max_camera_step, " ping_ms=", game.ping_ms)
	key.pressed = false
	Input.parse_input_event(key)
	if reverse_count > 0 or max_display_step > 0.22 or max_camera_step > 0.22 or p95 > 30.0 or frame_times[-1] > 50.0 or game.down_loss_percent < 0 or game.up_loss_percent < 0:
		push_error("live match failed smoothness or network telemetry checks")
		quit(1)
	else:
		quit(0)
