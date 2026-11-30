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
	game._spawn_spell_fx(2)
	var effect: Node3D = game.spell_fx[0]
	if not effect.visible:
		push_error("spell effect did not start")
		quit(1)
		return
	game._update_spell_fx(0.3)
	if effect.visible:
		push_error("spell effect did not expire")
		quit(1)
		return
	print("visual input ok")
	quit(0)
