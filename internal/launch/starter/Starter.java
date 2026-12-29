package tequila;

import java.io.BufferedReader;
import java.io.InputStreamReader;
import java.lang.reflect.InvocationTargetException;
import java.util.ArrayList;
import java.util.List;

/**
 * Starts the game with arguments that come from the launcher through a pipe, one
 * on each line. The first is the class to start. Other people and programs on
 * the computer can see the command line of a program, and the game's arguments
 * hold the key to the player's account.
 */
public final class Starter {
    public static void main(String[] none) throws Throwable {
        List<String> words = new ArrayList<>();
        BufferedReader in = new BufferedReader(new InputStreamReader(System.in, "UTF-8"));
        for (String word; (word = in.readLine()) != null; ) {
            words.add(word);
        }
        Class<?> game = Class.forName(words.remove(0));
        try {
            game.getMethod("main", String[].class).invoke(null, (Object) words.toArray(new String[0]));
        } catch (InvocationTargetException e) {
            throw e.getCause();
        }
    }
}
