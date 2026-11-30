extends SceneTree

func _initialize() -> void:
	call_deferred("_run")

func _run() -> void:
	var game: Variant = load("res://main.tscn").instantiate()
	root.add_child(game)
	await process_frame
	game.invert_mouse_x = false
	game.invert_mouse_y = false
	game.yaw = 0.0
	game.pitch = 0.0
	game._apply_mouse_motion(Vector2(100, 100))
	if game.yaw <= 0.0 or game.pitch >= 0.0:
		push_error("default mouse direction is inverted")
		quit(1)
		return
	game.invert_mouse_x = true
	game.invert_mouse_y = true
	game.yaw = 0.0
	game.pitch = 0.0
	game._apply_mouse_motion(Vector2(100, 100))
	if game.yaw >= 0.0 or game.pitch <= 0.0:
		push_error("mouse inversion settings do not apply")
		quit(1)
		return
	game.yaw = 0.0
	game.pitch = -0.25
	game.invert_mouse_y = false
	game.match_ready = true
	game.prediction_ready = true
	game.predicted_position = Vector3.ZERO
	game.last_snapshot_time = float(Time.get_ticks_msec()) / 1000.0
	game._process(1.0 / 60.0)
	var camera_position: Vector3 = game.camera.position
	var downward_direction: Vector3 = -game.camera.global_transform.basis.z
	game._apply_mouse_motion(Vector2(0, -167))
	game._process(1.0 / 60.0)
	var upward_direction: Vector3 = -game.camera.global_transform.basis.z
	if not game.camera.position.is_equal_approx(camera_position) or downward_direction.y >= 0.0 or upward_direction.y <= 0.0:
		push_error("vertical mouse motion moves the camera instead of rotating it")
		quit(1)
		return
	game.match_ready = false
	game._spawn_spell_fx(2)
	var effect: Node3D = game.spell_fx[0]
	if not effect.visible:
		push_error("spell effect did not start")
		quit(1)
		return
	game._update_spell_fx(0.6)
	if effect.visible:
		push_error("spell effect did not expire")
		quit(1)
		return
	var poses := {}
	for skill in 8:
		game._spawn_spell_fx(skill)
		game._update_cast_animations(0.1)
		var pose := str(game.left_sleeves[0].rotation, game.right_sleeves[0].rotation, game.staves[0].rotation, game.bodies[0].position.y, game.hoods[0].position.y)
		if poses.has(pose):
			push_error("skills share the same casting pose: %d and %d" % [poses[pose], skill])
			quit(1)
			return
		poses[pose] = skill
		game._update_spell_fx(0.1)
	game.players[0].position = Vector3.ZERO
	game.loot_nodes[0].visible = true
	game.loot_nodes[0].position = Vector3(2.5, 0, 0)
	game.loot_kinds[0] = 1
	game.loot_values[0] = 0
	if not game._pickup_hint().contains("F"):
		push_error("nearby loot has no pickup prompt")
		quit(1)
		return
	game.loot_nodes[0].position.x = 4.0
	if not game._pickup_hint().contains("ближе"):
		push_error("pickup prompt does not show range")
		quit(1)
		return
	game.prediction_ready = false
	game.prediction_sequences[1] = 1
	game.prediction_positions[1] = Vector3.ZERO
	game._reconcile_local_position(Vector3(180, 0, -2), 0)
	game._reconcile_local_position(Vector3(180, 0, -2), 1)
	if not game.predicted_position.is_equal_approx(Vector3(180, 0, -2)) or game.prediction_sequences[1] != -1:
		push_error("input history from before spawning moved the player")
		quit(1)
		return
	game.prediction_ready = false
	game._reconcile_local_position(Vector3(1, 0, 0), 0)
	game.predicted_position = Vector3(2, 0, 0)
	game.sequence = 2
	game.prediction_sequences[1] = 1
	game.prediction_positions[1] = Vector3(1.5, 0, 0)
	game.prediction_sequences[2] = 2
	game.prediction_positions[2] = Vector3(2, 0, 0)
	game._reconcile_local_position(Vector3(1.8, 0, 0), 1)
	if not game.predicted_position.is_equal_approx(Vector3(2, 0, 0)):
		push_error("small snapshot differences moved the local player")
		quit(1)
		return
	game._reconcile_local_position(Vector3(2.1, 0, 0), 1)
	if not game.predicted_position.is_equal_approx(Vector3(2.18, 0, 0)) or not game.prediction_positions[2].is_equal_approx(Vector3(2.18, 0, 0)):
		push_error("server correction was not smoothly applied to pending prediction")
		quit(1)
		return
	game.camera_follow_slot = -1
	var first_center: Vector3 = game._camera_center(Vector3(10, 1.5, 0), 0, 1.0 / 60.0)
	var smooth_center: Vector3 = game._camera_center(Vector3(11, 1.5, 0), 0, 1.0 / 60.0)
	if not first_center.is_equal_approx(Vector3(10, 1.5, 0)) or smooth_center.x <= 10.0 or smooth_center.x >= 11.0:
		push_error("camera does not smooth position corrections")
		quit(1)
		return
	print("visual input ok")
	quit(0)
